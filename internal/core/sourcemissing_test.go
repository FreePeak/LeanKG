package core

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/gitobj/gittest"
	"github.com/FreePeak/LeanKG/internal/store"
)

// The text of a changed file is read from git. Without git, an answer says the
// source is not there: in the line of the hit, and once for the answer.
func TestAnswerSaysWhenSourceCannotBeRead(t *testing.T) {
	ctx := context.Background()
	dir := gitRepoWithFile(t)
	gittest.WriteFile(t, dir, "call.go", "package main\n\nfunc Helper() {}\n\nfunc Caller() {\n\tHelper()\n}\n")
	gittest.Git(t, dir, "add", ".")
	gittest.Git(t, dir, "commit", "-m", "calls")
	e := indexedEngine(t, dir)
	if err := os.WriteFile(filepath.Join(dir, "call.go"), []byte("package main\n\nfunc Helper() {}\n\nfunc Caller() {\n\tHelper()\n}\n\n// changed\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	ask := func(action, q string) string {
		t.Helper()
		text, _, err := e.Compact(ctx, QueryRequest{Action: action, Query: q})
		if err != nil {
			t.Fatal(err)
		}
		return text
	}
	if got := ask("callers", "Helper"); strings.Contains(got, "not available") || !strings.Contains(got, "Helper()") {
		t.Fatalf("with git: %q", got)
	}

	t.Setenv("PATH", t.TempDir())
	e = New(reopened(t, e), Options{ProjectDir: dir}) // it has read nothing yet
	for _, c := range [][2]string{{"callers", "Helper"}, {"search", "Caller"}} {
		got := ask(c[0], c[1])
		if !strings.Contains(got, "[source not available: git is not available") || !strings.Contains(got, "-- source not available: git is not available") {
			t.Fatalf("%s: %q", c[0], got)
		}
	}
	resp, err := e.Query(ctx, QueryRequest{Action: "search", Query: "Caller"})
	if err != nil {
		t.Fatal(err)
	}
	if why, _ := resp["source_unavailable"].(string); !strings.Contains(why, "leankg index") {
		t.Fatalf("source_unavailable = %q", why)
	}
}

// reopened is a handle on the store of e that has read nothing yet.
func reopened(t *testing.T, e *Engine) store.Backend {
	t.Helper()
	st, err := store.OpenBackend(context.Background(), store.OpenOptions{DBPath: e.DBPath(), Mode: store.RW})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}
