package summarize

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/FreePeak/LeanKG/internal/flock"
	"github.com/FreePeak/LeanKG/internal/index"
)

// The meaning nodes are written under the index lock, so an index running at
// the same time cannot sweep half of them.
func TestNodesAreWrittenUnderTheIndexLock(t *testing.T) {
	t.Setenv("LEANKG_HOME", t.TempDir())
	f := newFixture(t, map[string]string{"a.go": "package a\n\nfunc A() {}\n"})
	unlock, err := index.TryLock(f.dir)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_, err = Run(ctx, f.st, Options{ProjectDir: f.dir, Chat: newFakeServer(t, nil).chat()})
	if !errors.Is(err, flock.ErrHeld) {
		t.Fatalf("Run while the index lock is held = %v, want ErrHeld", err)
	}
	if _, err := os.Stat(filepath.Join(f.dir, ".leankg", "summarize")); !os.IsNotExist(err) {
		t.Errorf("node files written without the lock: %v", err)
	}
}
