package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/flock"
	"github.com/FreePeak/LeanKG/internal/gitobj/gittest"
	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/projects"
	restauto "github.com/FreePeak/LeanKG/internal/rest/auto"
	"github.com/FreePeak/LeanKG/internal/store"
	"github.com/FreePeak/LeanKG/internal/webhook"
)

// TestGitWebhookUpdatesAndIndexesTheNamedProject drives the route the way serve
// mounts it: outside the bearer gate, the signature its only credential. The
// hub's checkout moves to the pushed commit and a child `leankg index` writes
// the graph.
func TestGitWebhookUpdatesAndIndexesTheNamedProject(t *testing.T) {
	exe := cliBinary(t)
	gittest.SkipWithoutGit(t)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("HOME", t.TempDir())
	t.Setenv("LEANKG_HOME", t.TempDir())
	t.Setenv("LEANKG_TOKEN_ADMIN", "gate-on")

	base := t.TempDir()
	remote := filepath.Join(base, "remote.git")
	writer, checkout := filepath.Join(base, "writer"), filepath.Join(base, "alpha")
	gittest.Git(t, base, "init", "--bare", remote)
	gittest.Git(t, base, "clone", remote, writer)
	push := func(name, content string) {
		gittest.WriteFile(t, writer, name, content)
		gittest.Git(t, writer, "add", name)
		gittest.Git(t, writer, "commit", "-m", name)
		gittest.Git(t, writer, "push", "origin", "HEAD")
	}
	push("go.mod", "module example.com/alpha\n")
	gittest.Git(t, base, "clone", remote, checkout)
	push("new.go", "package alpha\n\nfunc FromWebhook() {}\n")

	router := projects.NewRouter(t.TempDir(), projects.Config{ExtraDirs: []string{checkout}, Mode: store.RW, EngineName: store.EngineSQLite})
	t.Cleanup(func() { _ = router.Close() })
	jobs := restauto.NewJobs(context.Background())
	t.Cleanup(jobs.Stop)
	var logs []string
	hook := webhook.Handler(webhook.Config{
		Secret:  "s3cret",
		Resolve: registeredProject(router),
		Run:     updateAndIndex(exe, func(string) []string { return os.Environ() }),
		Go:      jobs.Go,
		Logf:    func(format string, args ...any) { logs = append(logs, format); t.Logf(format, args...) },
	})
	root := restRoot(nil, false, nil, hook, http.NotFoundHandler())

	body := `{"ref":"refs/heads/other"}`
	mac := hmac.New(sha256.New, []byte("s3cret"))
	mac.Write([]byte(body))
	req := httptest.NewRequest(http.MethodPost, webhook.Path+"?project=alpha", strings.NewReader(body))
	req.Header.Set("X-Hub-Signature-256", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	rec := httptest.NewRecorder()
	root.ServeHTTP(rec, req)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202: %s", rec.Code, rec.Body)
	}
	jobs.Wait()

	st, err := store.OpenBackend(context.Background(), store.OpenOptions{ProjectDir: checkout, Engine: store.EngineSQLite, Mode: store.RO})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	found, err := st.FindExact(context.Background(), "FromWebhook")
	if err != nil || len(found) != 1 {
		t.Fatalf("FromWebhook after the signal: %v, %v (log %v)", found, err, logs)
	}
}

// The update moves the checkout only under the index lock, so no index run sees
// it move; a shutdown while it waits leaves the checkout alone.
func TestWebhookUpdateWaitsForTheIndexLock(t *testing.T) {
	dir := t.TempDir()
	unlock, err := index.TryLock(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(unlock)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := fastForwardLocked(ctx, dir); !errors.Is(err, flock.ErrHeld) {
		t.Fatalf("update while the index lock is held: %v", err)
	}
}
