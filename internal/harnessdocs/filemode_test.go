package harnessdocs

import (
	"path/filepath"
	"testing"

	"github.com/FreePeak/LeanKG/internal/leankghome/modetest"
)

// The sync lock can be the first thing to make the central memory root.
func TestSyncLockMakesAPrivateRoot(t *testing.T) {
	modetest.PermissiveUmask(t)
	home := filepath.Join(t.TempDir(), "home")

	release, err := takeLock(filepath.Join(home, "memory"), false)
	if err != nil {
		t.Fatal(err)
	}
	defer release()

	modetest.Want(t, 0o700, home, filepath.Join(home, "memory"))
}
