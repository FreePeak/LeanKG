package webhook

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

const testSecret = "s3cret"

// rig is a handler over a fake update whose runs can be held open.
type rig struct {
	h       http.Handler
	release chan struct{}
	started chan string
	jobs    sync.WaitGroup
	mu      sync.Mutex
	logs    []string
}

func newRig(secret string, runErr error) *rig {
	r := &rig{release: make(chan struct{}), started: make(chan string, 16)}
	r.h = Handler(Config{
		Secret: secret,
		Resolve: func(name string) (string, bool) {
			return "/srv/" + name, name == "alpha"
		},
		Run: func(_ context.Context, dir string) (string, error) {
			r.started <- dir
			<-r.release
			return "abc123", runErr
		},
		Go: func(fn func(context.Context)) {
			r.jobs.Add(1)
			go func() {
				defer r.jobs.Done()
				fn(context.Background())
			}()
		},
		Logf: func(format string, args ...any) {
			r.mu.Lock()
			defer r.mu.Unlock()
			r.logs = append(r.logs, fmt.Sprintf(format, args...))
		},
	})
	return r
}

func (r *rig) post(project, body string, header map[string]string) int {
	req := httptest.NewRequest(http.MethodPost, Path+"?project="+project, strings.NewReader(body))
	for k, v := range header {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	r.h.ServeHTTP(rec, req)
	return rec.Code
}

func signed(secret, body string) map[string]string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(body))
	return map[string]string{"X-Hub-Signature-256": "sha256=" + hex.EncodeToString(mac.Sum(nil))}
}

func TestUnconfiguredWebhookIsNotFound(t *testing.T) {
	r := newRig("", nil)
	if code := r.post("alpha", "{}", signed("", "{}")); code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", code)
	}
}

func TestWebhookRefusesWhatItCannotTrust(t *testing.T) {
	r := newRig(testSecret, nil)
	body := `{"ref":"refs/heads/main"}`
	for name, tc := range map[string]struct {
		project string
		body    string
		header  map[string]string
		want    int
	}{
		"no credential":              {"alpha", body, nil, http.StatusUnauthorized},
		"wrong secret":               {"alpha", body, signed("other", body), http.StatusUnauthorized},
		"signature of another body":  {"alpha", body + " ", signed(testSecret, body), http.StatusUnauthorized},
		"not hex":                    {"alpha", body, map[string]string{"X-Hub-Signature-256": "sha256=zz"}, http.StatusUnauthorized},
		"wrong gitlab token":         {"alpha", body, map[string]string{"X-Gitlab-Token": "other"}, http.StatusUnauthorized},
		"unknown project":            {"beta", body, signed(testSecret, body), http.StatusNotFound},
		"unknown project, no secret": {"beta", body, nil, http.StatusUnauthorized},
		"oversize body":              {"alpha", strings.Repeat("a", maxBody+1), signed(testSecret, "x"), http.StatusRequestEntityTooLarge},
	} {
		if got := r.post(tc.project, tc.body, tc.header); got != tc.want {
			t.Errorf("%s: status = %d, want %d", name, got, tc.want)
		}
	}
	r.jobs.Wait()
	if len(r.started) != 0 {
		t.Fatalf("a refused signal started %d run(s)", len(r.started))
	}
}

func TestWebhookAcceptsBothProvidersAndRunsTheRegisteredDir(t *testing.T) {
	for name, header := range map[string]map[string]string{
		"github": signed(testSecret, `{"repository":{"clone_url":"https://elsewhere.invalid/x.git"}}`),
		"gitlab": {"X-Gitlab-Token": testSecret},
	} {
		r := newRig(testSecret, nil)
		if code := r.post("alpha", `{"repository":{"clone_url":"https://elsewhere.invalid/x.git"}}`, header); code != http.StatusAccepted {
			t.Fatalf("%s: status = %d, want 202", name, code)
		}
		if dir := <-r.started; dir != "/srv/alpha" {
			t.Errorf("%s: ran %q, want the registered dir", name, dir)
		}
		close(r.release)
		r.jobs.Wait()
		if len(r.logs) != 1 || !strings.Contains(r.logs[0], "abc123") || !strings.Contains(r.logs[0], "ok") {
			t.Errorf("%s: log = %q, want one ok line with the commit", name, r.logs)
		}
	}
}

// TestSignalsDuringARunCoalesceIntoOneMore: one run per project at a time, and
// however many signals arrive meanwhile they cost one further run.
func TestSignalsDuringARunCoalesceIntoOneMore(t *testing.T) {
	r := newRig(testSecret, errors.New("fetch https://user:hunter22@host.invalid failed"))
	header := signed(testSecret, "{}")
	r.post("alpha", "{}", header)
	<-r.started
	for range 5 {
		if code := r.post("alpha", "{}", header); code != http.StatusAccepted {
			t.Fatalf("status = %d, want 202 while a run is in progress", code)
		}
	}
	if len(r.started) != 0 {
		t.Fatal("a second run started beside the first")
	}
	close(r.release)
	r.jobs.Wait()
	if len(r.started) != 1 {
		t.Fatalf("runs after the first = %d, want 1", len(r.started))
	}
	if len(r.logs) != 2 || strings.Contains(r.logs[0], "hunter22") || !strings.Contains(r.logs[0], "failed") {
		t.Fatalf("log = %q, want two failure lines without the credential", r.logs)
	}
}
