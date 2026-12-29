package core_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/core"
	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/store"
)

// otherVersion indexes a small module and then records version(the one the run
// recorded) as the extractor version of the store.
func otherVersion(t *testing.T, version func(string) string) (*core.Engine, store.Backend) {
	t.Helper()
	ctx, dir := context.Background(), t.TempDir()
	for name, src := range map[string]string{
		"go.mod":   "module x\n\ngo 1.24\n",
		"lib/k.go": "package lib\n\nfunc Get() int { return 1 }\n",
		"use/u.go": "package use\n\nimport \"x/lib\"\n\nfunc F() int { return lib.Get() }\n",
	} {
		if err := os.MkdirAll(filepath.Join(dir, filepath.Dir(name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	st, err := store.OpenBackend(ctx, store.OpenOptions{DBPath: filepath.Join(t.TempDir(), "s.db"), Mode: store.RW})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := index.IndexDir(ctx, st, dir); err != nil {
		t.Fatal(err)
	}
	cur, _, err := st.KVGet(ctx, "index", "extractor_version")
	if err != nil || cur == "" {
		t.Fatalf("recorded version %q, %v", cur, err)
	}
	if err := st.KVSet(ctx, "index", "extractor_version", version(cur)); err != nil {
		t.Fatal(err)
	}
	e := core.New(st, core.Options{ProjectDir: dir})
	if err := e.RefreshInventory(ctx); err != nil {
		t.Fatal(err)
	}
	return e, st
}

// An index another LeanKG built is never complete and never fresh.
func TestIndexOfAnotherVersion(t *testing.T) {
	const why = "built by another LeanKG version"
	for label, version := range map[string]func(string) string{
		"older":      func(string) string { return "41" },
		"missing":    func(string) string { return "" },
		"other tier": func(cur string) string { return cur + "-tstree" },
	} {
		t.Run(label, func(t *testing.T) {
			e, st := otherVersion(t, version)
			ctx := context.Background()
			for _, style := range []core.CompactStyle{{CLI: true}, {}} {
				run := "run import action=repo"
				if style.CLI {
					run = "run: leankg index ."
				}
				for _, req := range []core.QueryRequest{
					{Action: "callers", Query: "lib/k.go::Get"},
					{Action: "impact", Query: "lib/k.go::Get"},
					{Action: "callees", Query: "use/u.go::F"},
					{Action: "context", Query: "lib/k.go::Get"},
					{Action: "path", Query: "use/u.go::F", Args: map[string]any{"to": "lib/k.go::Get"}},
					{Query: "Get"},
					{Action: "callers", Query: "NoSuchName"},
				} {
					req.Style = style
					text := compactText(t, e, req)
					miss := req.Query == "NoSuchName"
					if !strings.Contains(text, "index "+why+", "+run) || !miss && !strings.Contains(text, "not verified") || strings.Contains(text, "complete") {
						t.Errorf("%s %s:\n%s", req.Action, req.Query, text)
					}
				}
			}
			status, err := e.Status(ctx)
			if err != nil {
				t.Fatal(err)
			}
			listed, _, err := core.ListStatus(ctx, st)
			if err != nil {
				t.Fatal(err)
			}
			structured, err := e.Query(ctx, core.QueryRequest{Action: "callers", Query: "lib/k.go::Get"})
			if err != nil {
				t.Fatal(err)
			}
			for from, got := range map[string]map[string]any{"status": status, "list": listed, "answer": structured} {
				reason, _ := got["index_outdated"].(string)
				if got["freshness"] != store.FreshnessPossiblyStale || !strings.Contains(reason, why) {
					t.Errorf("%s: freshness %v, reason %q", from, got["freshness"], reason)
				}
			}
			// The run that repairs it is seen by an engine already open.
			if _, err := index.IndexDir(ctx, st, core.ProjectDirOf(e)); err != nil {
				t.Fatal(err)
			}
			if err := e.RefreshInventory(ctx); err != nil {
				t.Fatal(err)
			}
			text := compactText(t, e, core.QueryRequest{Action: "callers", Query: "lib/k.go::Get"})
			if !strings.Contains(text, "complete; index fresh") {
				t.Errorf("after the rebuild:\n%s", text)
			}
		})
	}
}
