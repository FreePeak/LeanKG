package index

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/FreePeak/LeanKG/internal/leankghome/modetest"
)

// The lock is often the first thing to make the LeanKG home, so it makes it
// private; the project directory keeps its mode.
func TestLockMakesAPrivateHome(t *testing.T) {
	modetest.PermissiveUmask(t)
	home := filepath.Join(t.TempDir(), "home")
	t.Setenv("LEANKG_HOME", home)
	project := t.TempDir()
	if err := os.Chmod(project, 0o755); err != nil {
		t.Fatal(err)
	}

	unlock, err := TryLock(project)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()

	modetest.Want(t, 0o700, home, filepath.Join(home, "locks"))
	modetest.Want(t, 0o755, project)
}
