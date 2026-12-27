package memory

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/FreePeak/LeanKG/internal/flock"
)

// bankLockFile guards the bank files across processes. It sits under the root,
// beside banks/.
const bankLockFile = "banks.lock"

// lockBanks takes the bank mutex and the cross-process lock, so an append from
// one process never lands between another's read and rename. The returned func
// releases both. It is not re-entrant.
func (m *Memory) lockBanks() (func(), error) {
	m.bankMu.Lock()
	release, err := lockFile(filepath.Join(m.root, bankLockFile))
	if err != nil {
		m.bankMu.Unlock()
		return nil, err
	}
	return func() {
		release()
		m.bankMu.Unlock()
	}, nil
}

func lockFile(path string) (func(), error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("memory: create root: %w", err)
	}
	release, err := flock.Lock(path)
	if err != nil {
		return nil, fmt.Errorf("memory: lock banks: %w", err)
	}
	return release, nil
}
