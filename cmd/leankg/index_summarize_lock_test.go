package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/summarize"
)

// The LLM calls of the post-index summarize pass do not hold the index lock.
func TestIndexSummarizesWithoutTheIndexLock(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("LEANKG_HOME", t.TempDir())
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.go"), []byte("package a\n\nfunc A() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var calls, locked atomic.Int32
	llm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		if unlock, err := index.TryLock(dir); err != nil {
			locked.Add(1)
		} else {
			unlock()
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"a summary"}}]}`))
	}))
	defer llm.Close()
	t.Setenv(summarize.AfterIndexEnv, "1")
	t.Setenv("LEANKG_LLM_BASE_URL", llm.URL)
	t.Setenv("LEANKG_LLM_MODEL", "test-model")
	for name, run := range map[string]func() error{
		"index": func() error { return cmdIndex(t.Context(), []string{"--no-embed", "--project", dir, dir}) },
		"setup": func() error { _, err := cliStages{out: os.Stderr}.IndexOne(t.Context(), dir, "", false); return err },
	} {
		calls.Store(0)
		locked.Store(0)
		if err := os.WriteFile(filepath.Join(dir, "a.go"), []byte("package a\n\n// "+name+"\nfunc A() {}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := run(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if calls.Load() == 0 || locked.Load() != 0 {
			t.Errorf("%s: %d LLM calls, %d of them under the index lock", name, calls.Load(), locked.Load())
		}
	}
}
