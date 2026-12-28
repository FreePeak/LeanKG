package leankghome

import (
	"os/user"
	"path/filepath"
	"testing"
)

// A test that forgets to set a home must not reach the user's own.
func TestNoTestReachesTheRealHome(t *testing.T) {
	u, err := user.Current()
	if err != nil {
		t.Skipf("no current user: %v", err)
	}
	owned := filepath.Join(u.HomeDir, ".leankg")
	t.Setenv("LEANKG_HOME", "")
	t.Setenv("HOME", u.HomeDir)
	if got := Dir(); got == owned {
		t.Error("Dir() is the real home under go test")
	}
	if got := Under(u.HomeDir); got == owned {
		t.Error("Under() is the real home under go test")
	}
	fake := t.TempDir()
	if got, want := Under(fake), filepath.Join(fake, ".leankg"); got != want {
		t.Errorf("Under(fake) = %q, want %q", got, want)
	}
}
