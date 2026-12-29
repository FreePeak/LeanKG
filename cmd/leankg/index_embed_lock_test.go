package main

import (
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"sync/atomic"
	"testing"

	"github.com/FreePeak/LeanKG/internal/index"
)

// TestIndexReleasesIndexLockBeforeEmbed: the embed stage can run for minutes
// and has its own lock, so another session's index must not be turned away
// while it runs.
func TestIndexReleasesIndexLockBeforeEmbed(t *testing.T) {
	hookEnv(t, "10")
	t.Setenv("LEANKG_HOME", t.TempDir())
	dir := t.TempDir()
	writeThreeGoFiles(t, dir)

	srv, hits := embedServer(t, 4)
	backend, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	var held atomic.Int32
	proxy := httputil.NewSingleHostReverseProxy(backend)
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		unlock, err := index.TryLock(dir)
		if err != nil {
			held.Add(1)
		} else {
			unlock()
		}
		proxy.ServeHTTP(w, r)
	}))
	t.Cleanup(front.Close)
	t.Setenv("LEANKG_EMBED_PROVIDER", "local")
	t.Setenv("LEANKG_EMBED_BASE_URL", front.URL+"/v1")
	t.Setenv("LEANKG_EMBED_MODEL", "")

	stdout, stderr, code := runCLIIn(t, dir, "index", dir)
	if code != 0 {
		t.Fatalf("index: exit %d\nstdout: %s\nstderr: %s", code, stdout, stderr)
	}
	if hits.Load() == 0 {
		t.Fatalf("embed stage never ran:\n%s\n%s", stdout, stderr)
	}
	if n := held.Load(); n != 0 {
		t.Errorf("index lock was held during %d provider request(s)", n)
	}
}
