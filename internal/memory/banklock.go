package memory

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/FreePeak/LeanKG/internal/flock"
)

// bankLockFile guards the bank files across processes. It sits under the root,
// beside banks/.
const bankLockFile = "banks.lock"

// bankLockWait bounds the wait for the cross-process lock. A holder keeps it for
// one bank write; only an index rebuild takes longer. It is under the session
// hook's budget, so a stuck holder cannot hang a session start.
var bankLockWait = 2 * time.Second

// lockBanks takes the bank mutex and the cross-process lock, so an append from
// one process never lands between another's read and rename. The returned func
// releases both. It is not re-entrant. It gives up when ctx is done or after
// bankLockWait, so a writer that must not be cancelled mid-write (a ctx without
// cancel) still does not wait for ever to start.
func (m *Memory) lockBanks(ctx context.Context) (func(), error) {
	m.bankMu.Lock()
	release, err := lockFile(ctx, filepath.Join(m.root, bankLockFile))
	if err != nil {
		m.bankMu.Unlock()
		return nil, err
	}
	return func() {
		release()
		m.bankMu.Unlock()
	}, nil
}

func lockFile(ctx context.Context, path string) (func(), error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("memory: create root: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, bankLockWait)
	defer cancel()
	release, err := flock.LockContext(ctx, path)
	// Its text names the lock file's full path, which an error must not show.
	if errors.Is(err, flock.ErrHeld) {
		return nil, fmt.Errorf("memory: lock banks: another process is writing: %w", flock.ErrHeld)
	}
	if err != nil {
		return nil, fmt.Errorf("memory: lock banks: %w", err)
	}
	return release, nil
}
