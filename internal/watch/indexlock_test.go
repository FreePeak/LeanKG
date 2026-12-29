package watch

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/FreePeak/LeanKG/internal/flock"
)

// A flush waits for another writer of the store; a stopped watcher gives up.
func TestFlushWaitsForTheIndexLock(t *testing.T) {
	st, proj := openStore(t), t.TempDir()
	if err := os.MkdirAll(filepath.Join(proj, ".leankg"), 0o755); err != nil {
		t.Fatal(err)
	}
	unlock, err := flock.TryLock(filepath.Join(proj, ".leankg", "index.lock"))
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := flushIndex(ctx, st, proj, Options{}); !errors.Is(err, flock.ErrHeld) {
		t.Fatalf("flush while the lock is held: %v", err)
	}
}
