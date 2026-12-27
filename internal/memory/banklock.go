package memory

import (
	"context"
	"errors"
	"fmt"
	"os"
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

// rebuildLockWait bounds the wait of an index rebuild, whose holder may be
// rebuilding a large index. ctx ends it earlier.
var rebuildLockWait = 10 * time.Minute

// lockBanks takes the bank mutex and the cross-process lock, so an append from
// one process never lands between another's read and rename. The returned func
// releases both. It is not re-entrant. It gives up when ctx is done or after
// bankLockWait, so a writer that must not be cancelled mid-write (a ctx without
// cancel) still does not wait for ever to start.
func (m *Memory) lockBanks(ctx context.Context) (func(), error) {
	// A writer that must not be cancelled passes a ctx without cancel, which
	// ready still ends after prepareWait.
	if err := m.ready(ctx); err != nil {
		return nil, err
	}
	return m.lockBanksWithin(ctx, bankLockWait)
}

// lockBanksWithin is lockBanks without the wait for the index, for the rebuild.
func (m *Memory) lockBanksWithin(ctx context.Context, wait time.Duration) (func(), error) {
	m.bankMu.Lock()
	release, err := m.lockFile(ctx, wait)
	if err != nil {
		m.bankMu.Unlock()
		return nil, err
	}
	return func() {
		release()
		m.bankMu.Unlock()
	}, nil
}

// lockFile takes the lock on the tree's bankLockFile.
func (m *Memory) lockFile(ctx context.Context, wait time.Duration) (func(), error) {
	if err := m.makeTree(); err != nil {
		return nil, fmt.Errorf("memory: create root: %w", err)
	}
	tree, err := m.files()
	if err != nil {
		return nil, fmt.Errorf("memory: lock banks: %w", err)
	}
	defer tree.Close()
	f, err := tree.OpenFile(bankLockFile, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, fmt.Errorf("memory: lock banks: %w", confined(bankLockFile, err))
	}
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	release, err := flock.LockFileContext(ctx, f)
	// Its text names the lock file's full path, which an error must not show.
	if errors.Is(err, flock.ErrHeld) {
		return nil, fmt.Errorf("memory: lock banks: another process is writing: %w", flock.ErrHeld)
	}
	if err != nil {
		return nil, fmt.Errorf("memory: lock banks: %w", err)
	}
	return release, nil
}
