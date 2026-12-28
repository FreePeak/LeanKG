package registry

import (
	"path/filepath"
	"testing"

	"github.com/FreePeak/LeanKG/internal/leankghome/modetest"
)

// Saving the registry can be the first thing to make the LeanKG home.
func TestSaveMakesAPrivateHome(t *testing.T) {
	modetest.PermissiveUmask(t)
	userHome := t.TempDir()
	t.Setenv("HOME", userHome)
	t.Setenv("LEANKG_HOME", "")

	reg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if err := reg.Save(); err != nil {
		t.Fatal(err)
	}

	modetest.Want(t, 0o700, filepath.Join(userHome, ".leankg"))
}
