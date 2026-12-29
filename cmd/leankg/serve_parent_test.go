package main

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/FreePeak/LeanKG/internal/gitobj/gittest"
	"github.com/FreePeak/LeanKG/internal/store"
)

// A server started in a parent folder with the per-project layout writes no
// store there, and answers from the repositories below.
func TestServeInAParentFolderWritesNoStoreThere(t *testing.T) {
	needCLI(t)
	gittest.SkipWithoutGit(t)
	serveEnv(t)
	isolateIndex(t)
	t.Setenv(store.StoreLayoutEnv, store.StoreLayoutProject)
	parent := filepath.Join(t.TempDir(), "parent")
	const uses = "package x\n\nfunc Target() {}\n\nfunc Use() { Target() }\n"
	parentRepo(t, parent, "a", uses)
	parentRepo(t, parent, "b", uses)
	if err := cmdIndex(context.Background(), []string{"--no-embed", "--repos", parent}); err != nil {
		t.Fatal(err)
	}
	addr := "127.0.0.1:" + freePortStr(t)
	stop := startStopped(t, "--project", parent, "--rest", addr)
	out := postQuery(t, addr, `{"action":"callers","query":"Target","format":"compact"}`)
	for _, want := range []string{"a/src/x.go:5", "b/src/x.go:5"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in: %s", want, out)
		}
	}
	// JSON asks one project only: it says so, and never "nothing indexed".
	for _, body := range []string{
		`{"action":"callers","query":"Target"}`,
		`{"action":"search","query":"Target","format":"json"}`,
		`{"action":"explain","query":"Target"}`,
	} {
		out := postQuery(t, addr, body)
		if strings.Contains(out, "no elements indexed") || !strings.Contains(out, "project=") || !strings.Contains(out, "a, b") {
			t.Errorf("%s answered: %s", body, out)
		}
	}
	stop()
	if _, err := os.Stat(filepath.Join(parent, ".leankg")); err == nil {
		t.Error("serve wrote .leankg into the parent folder")
	}
}

// postQuery posts body to the query route once the server listens.
func postQuery(t *testing.T, addr, body string) string {
	t.Helper()
	for start := time.Now(); ; time.Sleep(20 * time.Millisecond) {
		res, err := http.Post("http://"+addr+"/api/v1/query", "application/json", strings.NewReader(body))
		if err == nil {
			defer res.Body.Close()
			out, err := io.ReadAll(res.Body)
			if err != nil {
				t.Fatal(err)
			}
			return string(out)
		}
		if time.Since(start) > 30*time.Second {
			t.Fatal(err)
		}
	}
}
