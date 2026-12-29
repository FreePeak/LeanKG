// Package webhook receives the git push signal that tells a server to update
// one of its own checkouts and reindex it:
//
//	POST /api/v1/webhook/git?project=<name>
//
// A git host cannot send a LeanKG bearer token, so the route sits outside the
// bearer gate and carries its own credential: GitHub's HMAC of the raw body, or
// GitLab's secret token. The payload is only a signal. Nothing in it (URL, ref,
// path, command) is read; the project is one the server already registered, and
// what gets fetched is that checkout's own upstream.
package webhook

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"

	"github.com/FreePeak/LeanKG/internal/httpx"
	"github.com/FreePeak/LeanKG/internal/setupcfg"
	"github.com/FreePeak/LeanKG/internal/telemetry"
)

// Path is the route, and SecretEnv the variable whose value turns it on.
const (
	Path      = "/api/v1/webhook/git"
	SecretEnv = setupcfg.WebhookSecretEnv
)

// maxBody bounds the signed body. A push payload lists its commits, so it is
// allowed more than the API's JSON bodies (httpx.MaxBodyBytes).
const maxBody = 5 << 20

// Config is what the server wires the route to.
type Config struct {
	// Secret is the shared secret; empty turns the route off (404).
	Secret string
	// Resolve maps a ?project= name to a registered project directory.
	Resolve func(name string) (dir string, ok bool)
	// Run updates the checkout at dir and reindexes it, returning the commit
	// the checkout is on (the unchanged one when it could not move).
	Run func(ctx context.Context, dir string) (commit string, err error)
	// Go runs a background job on the server's lifetime; its ctx is cancelled
	// at shutdown, and the server waits for the job.
	Go func(func(context.Context))
	// Logf receives one line per finished run.
	Logf func(format string, args ...any)
}

type hook struct {
	cfg Config

	mu sync.Mutex
	// running holds the projects with a run in progress; true asks for one
	// more run after it.
	running map[string]bool
}

// Handler serves the route.
func Handler(cfg Config) http.Handler {
	return &hook{cfg: cfg, running: map[string]bool{}}
}

func (h *hook) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if h.cfg.Secret == "" {
		http.NotFound(w, r)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			httpx.WriteMessage(w, http.StatusRequestEntityTooLarge, "webhook: body too large")
			return
		}
		httpx.WriteMessage(w, http.StatusBadRequest, "webhook: cannot read the body")
		return
	}
	if !authentic(r.Header, body, h.cfg.Secret) {
		httpx.WriteMessage(w, http.StatusUnauthorized, "webhook: missing or wrong signature")
		return
	}
	// Resolved only for an authenticated caller, and the refusal names nothing.
	name := r.URL.Query().Get("project")
	dir, ok := h.cfg.Resolve(name)
	if !ok {
		httpx.WriteMessage(w, http.StatusNotFound, "webhook: unknown project")
		return
	}
	h.signal(name, dir)
	httpx.WriteJSON(w, http.StatusAccepted, map[string]any{"accepted": true})
}

// authentic checks GitHub's X-Hub-Signature-256 when present, else GitLab's
// X-Gitlab-Token, both in constant time.
func authentic(header http.Header, body []byte, secret string) bool {
	if signature := header.Get("X-Hub-Signature-256"); signature != "" {
		got, err := hex.DecodeString(strings.TrimPrefix(signature, "sha256="))
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write(body)
		return err == nil && hmac.Equal(got, mac.Sum(nil))
	}
	// Hashed first, so the comparison does not reveal the secret's length.
	got := sha256.Sum256([]byte(header.Get("X-Gitlab-Token")))
	want := sha256.Sum256([]byte(secret))
	return subtle.ConstantTimeCompare(got[:], want[:]) == 1
}

// signal starts a run for dir, or notes that the one in progress must be
// followed by another: any number of signals during a run cost one more.
func (h *hook) signal(name, dir string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, busy := h.running[dir]; busy {
		h.running[dir] = true
		return
	}
	h.running[dir] = false
	h.cfg.Go(func(ctx context.Context) {
		for {
			commit, err := h.cfg.Run(ctx, dir)
			if err != nil {
				h.cfg.Logf("webhook: project %q failed at commit %q: %s", name, commit, telemetry.Redact(err.Error()))
			} else {
				h.cfg.Logf("webhook: project %q ok at commit %q", name, commit)
			}
			h.mu.Lock()
			again := h.running[dir] && ctx.Err() == nil
			if again {
				h.running[dir] = false
			} else {
				delete(h.running, dir)
			}
			h.mu.Unlock()
			if !again {
				return
			}
		}
	})
}
