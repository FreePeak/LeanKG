package core

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/flock"
)

func holdIndexLock(t *testing.T, dir string) func() {
	t.Helper()
	unlock, err := flock.TryLock(filepath.Join(dir, ".leankg", "index.lock"))
	if err != nil {
		t.Fatal(err)
	}
	return unlock
}

// While another writer holds the index lock, an import gives up after its bound
// with an error that says why, and IndexDir does not wait at all. Neither writes.
func TestIndexingWaitsForNoSecondWriter(t *testing.T) {
	t.Setenv("LEANKG_HOME", t.TempDir())
	dir := writeProject(t)
	e := engineAt(t, dir)
	if err := os.MkdirAll(filepath.Join(dir, ".leankg"), 0o755); err != nil {
		t.Fatal(err)
	}
	prev := importLockWait
	importLockWait = 0
	t.Cleanup(func() { importLockWait = prev })
	unlock := holdIndexLock(t, dir)
	ctx := context.Background()

	_, err := e.Import(ctx, ImportRequest{Action: "repo", Path: "."})
	// Import scrubs server paths out of its errors, so only the text survives.
	if err == nil || !strings.Contains(err.Error(), "another index of this project is still running") {
		t.Fatalf("import while the lock is held: %v", err)
	}
	if _, err := e.IndexDir(ctx, dir, nil); !errors.Is(err, flock.ErrHeld) {
		t.Fatalf("IndexDir while the lock is held: %v", err)
	}
	if n := count(t, e); n != 0 {
		t.Fatalf("%d elements written while the lock was held", n)
	}

	unlock()
	if _, err := e.Import(ctx, ImportRequest{Action: "repo", Path: "."}); err != nil {
		t.Fatalf("import after the lock was released: %v", err)
	}
}
