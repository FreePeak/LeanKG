package index

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/FreePeak/LeanKG/internal/store"
)

// sweepCounter counts which orphan sweep a run asked for.
type sweepCounter struct {
	store.Backend
	whole, scoped int
}

func (s *sweepCounter) DeleteOrphanRelationships(ctx context.Context, relTypes ...string) (int, error) {
	s.whole++
	return s.Backend.DeleteOrphanRelationships(ctx, relTypes...)
}

func (s *sweepCounter) DeleteOrphanRelationshipsAmong(ctx context.Context, names []string, relTypes ...string) (int, error) {
	s.scoped++
	return s.Backend.(scopedSweeper).DeleteOrphanRelationshipsAmong(ctx, names, relTypes...)
}

// A first run sweeps the whole store; a run over changes sweeps only what it
// touched and still leaves no orphan edge, whether a symbol or a file went.
func TestIncrementalRunSweepsOnlyWhatItTouched(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	write := func(rel, body string) {
		t.Helper()
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module example.com/m\n\ngo 1.24\n")
	write("lib/lib.go", "package lib\n\nfunc Gone() {}\n\nfunc Kept() {}\n")
	write("lib/other.go", "package lib\n\nfunc Other() {}\n")
	write("app/app.go", "package app\n\nimport \"example.com/m/lib\"\n\nfunc Run() {\n\tlib.Gone()\n\tlib.Kept()\n\tlib.Other()\n}\n")

	opened, err := store.OpenBackend(ctx, store.OpenOptions{DBPath: filepath.Join(t.TempDir(), "s.db"), Mode: store.RW})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = opened.Close() })
	if err := opened.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	st := &sweepCounter{Backend: opened}
	run := func() {
		t.Helper()
		if _, err := IndexDir(ctx, st, dir); err != nil {
			t.Fatal(err)
		}
	}
	calls := func() map[string]bool {
		t.Helper()
		rels, err := st.Outgoing(ctx, "app/app.go::Run")
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]bool{}
		for _, r := range rels {
			if r.RelType == "calls" {
				got[r.Target] = true
			}
		}
		return got
	}
	run()
	if st.whole != 1 || st.scoped != 0 {
		t.Fatalf("first run: whole=%d scoped=%d, want 1 and 0", st.whole, st.scoped)
	}
	if got := calls(); !got["lib/lib.go::Gone"] || !got["lib/other.go::Other"] {
		t.Fatalf("calls after the first run = %v", got)
	}

	// app.go is not touched, so its edges into lib are only removed by the sweep.
	write("lib/lib.go", "package lib\n\nfunc Kept() {}\n")
	if err := os.Remove(filepath.Join(dir, "lib/other.go")); err != nil {
		t.Fatal(err)
	}
	run()
	if st.whole != 1 || st.scoped != 1 {
		t.Fatalf("second run: whole=%d scoped=%d, want 1 and 1", st.whole, st.scoped)
	}
	if got := calls(); len(got) != 1 || !got["lib/lib.go::Kept"] {
		t.Errorf("calls after the change = %v, want only Kept", got)
	}
	if n, err := opened.DeleteOrphanRelationships(ctx, graphEdgeTypes...); err != nil || n != 0 {
		t.Errorf("orphans left by the scoped sweep = %d, %v", n, err)
	}
}
