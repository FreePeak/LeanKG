package main

import (
	"path/filepath"
	"testing"

	"github.com/FreePeak/LeanKG/internal/leankghome/modetest"
)

// The embed lock sits beside the store, so on the shared layout it can be what
// makes the LeanKG home.
func TestLockMakesAPrivateHome(t *testing.T) {
	modetest.PermissiveUmask(t)
	home := filepath.Join(t.TempDir(), "home")
	t.Setenv("LEANKG_HOME", home)
	t.Setenv("LEANKG_STORE_LAYOUT", "")

	unlock, err := lock(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()

	modetest.Want(t, 0o700, home)
}
