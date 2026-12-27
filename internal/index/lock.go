package index

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/FreePeak/LeanKG/internal/flock"
)

// The index lock of one project store: at most one process writes a project's
// graph at a time. Two concurrent runs lose relationships for good, because the
// orphan sweep of one run removes edges into a file the other has deleted and
// not yet rewritten. Every writer (index, refresh, import, watch, start-up
// auto-index, the maintenance reconcile and sweep, a received push) takes it.
//
// It is one lock per project directory, also in the shared store: every row an
// index writes or sweeps is scoped to its project.

// LockWait is how long a caller that reports back (MCP import, gc, vacuum)
// waits for another writer before it gives up.
const LockWait = 2 * time.Minute

// LockPath is the lock file of the project at projectDir.
func LockPath(projectDir string) string {
	return filepath.Join(projectDir, ".leankg", "index.lock")
}

// TryLock takes the lock without waiting. It returns flock.ErrHeld when another
// writer has it. The returned func releases the lock.
func TryLock(projectDir string) (func(), error) {
	path, err := lockFile(projectDir)
	if err != nil {
		return nil, err
	}
	return flock.TryLock(path)
}

// Lock waits for the lock until ctx is done.
func Lock(ctx context.Context, projectDir string) (func(), error) {
	path, err := lockFile(projectDir)
	if err != nil {
		return nil, err
	}
	return flock.LockContext(ctx, path)
}

func lockFile(projectDir string) (string, error) {
	path := LockPath(projectDir)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", fmt.Errorf("create .leankg: %w", err)
	}
	return path, nil
}
