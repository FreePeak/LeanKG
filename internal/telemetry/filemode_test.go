package telemetry

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/FreePeak/LeanKG/internal/leankghome/modetest"
)

// The ledger records what was asked of the projects, so it is its owner's
// alone: when it is new, and after a writer opens one an older release left.
func TestLedgerIsReadableByItsOwnerOnly(t *testing.T) {
	modetest.PermissiveUmask(t)
	ctx := context.Background()
	userHome := t.TempDir()
	t.Setenv("HOME", userHome)
	t.Setenv("LEANKG_HOME", "")
	home := filepath.Join(userHome, ".leankg")
	path := DBPath(home)
	open := func(readOnly bool) {
		t.Helper()
		s, err := OpenSQLite(ctx, path, readOnly)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = s.Close() })
	}

	open(false)
	modetest.Want(t, 0o600, modetest.Database(path)...)
	modetest.Want(t, 0o700, home)

	modetest.Loosen(t, path)
	if err := os.Chmod(home, 0o755); err != nil {
		t.Fatal(err)
	}
	open(true)
	modetest.Want(t, 0o644, modetest.Database(path)...)
	modetest.Want(t, 0o755, home)
	open(false)
	modetest.Want(t, 0o600, modetest.Database(path)...)
	modetest.Want(t, 0o700, home)
}

// Processes that start together on a new ledger all open it.
func TestConcurrentFirstOpenOfALedger(t *testing.T) {
	ctx := context.Background()
	for round := range 20 {
		path := DBPath(t.TempDir())
		start := make(chan struct{})
		errs := make([]error, 6)
		var wg sync.WaitGroup
		for i := range errs {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				s, err := OpenSQLite(ctx, path, false)
				if err == nil {
					err = s.Close()
				}
				errs[i] = err
			}()
		}
		close(start)
		wg.Wait()
		for _, err := range errs {
			if err != nil {
				t.Fatalf("round %d: %v", round, err)
			}
		}
		s, err := OpenSQLite(ctx, path, true)
		if err != nil {
			t.Fatal(err)
		}
		var vacuum int
		var journal string
		err = errors.Join(s.db.QueryRowContext(ctx, `PRAGMA auto_vacuum`).Scan(&vacuum),
			s.db.QueryRowContext(ctx, `PRAGMA journal_mode`).Scan(&journal), s.Close())
		if err != nil || vacuum != 2 || journal != "wal" {
			t.Fatalf("round %d: auto_vacuum=%d journal_mode=%q (err %v), want 2 and wal", round, vacuum, journal, err)
		}
	}
}
