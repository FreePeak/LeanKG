package index

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/FreePeak/LeanKG/internal/store"
)

// stopsMidRun records a stop reason when the run first reads its context: the
// memory watch can write one for a run that still ends.
type stopsMidRun struct {
	context.Context
	once *sync.Once
	note func(string)
}

func (c stopsMidRun) Value(key any) any {
	c.once.Do(func() { c.note("ended for memory") })
	return c.Context.Value(key)
}

func TestARunThatEndsWellLeavesNoStopReason(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.go"), []byte("package a\n\nfunc A() {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	at := store.OpenOptions{DBPath: filepath.Join(t.TempDir(), "s.db"), Mode: store.RW}
	st, err := store.OpenBackend(ctx, at)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	noted := false
	note := store.StopNoterAt(at)
	run := stopsMidRun{ctx, new(sync.Once), func(why string) { note(why); noted = store.StoppedReason(st) != "" }}
	if _, err := IndexDir(run, st, dir); err != nil {
		t.Fatal(err)
	}
	if !noted {
		t.Fatal("no reason was recorded during the run")
	}
	if why := store.StoppedReason(st); why != "" {
		t.Errorf("after a run that ended well: %q", why)
	}
}
