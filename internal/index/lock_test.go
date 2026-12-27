package index

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/FreePeak/LeanKG/internal/flock"
)

// mustHold takes the lock of dir and releases it when the test ends.
func mustHold(t *testing.T, dir string) {
	t.Helper()
	unlock, err := TryLock(dir)
	if err != nil {
		t.Fatalf("TryLock: %v", err)
	}
	t.Cleanup(unlock)
}

func mustBeHeld(t *testing.T, dir, why string) {
	t.Helper()
	unlock, err := TryLock(dir)
	if err == nil {
		unlock()
	}
	if !errors.Is(err, flock.ErrHeld) {
		t.Fatalf("%s: TryLock = %v, want ErrHeld", why, err)
	}
}

func chmod(t *testing.T, dir string, mode os.FileMode) {
	t.Helper()
	if err := os.Chmod(dir, mode); err != nil {
		t.Fatal(err)
	}
}

// A project directory this process cannot write is still locked, and a process
// that can write it picks the same lock.
func TestLockReadOnlyProject(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores permissions")
	}
	t.Setenv("LEANKG_HOME", t.TempDir())
	dir := t.TempDir()
	chmod(t, dir, 0o555)
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	mustHold(t, dir)
	mustBeHeld(t, dir, "second read-only taker")
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	mustBeHeld(t, link, "symlinked path")
	chmod(t, dir, 0o755)
	mustBeHeld(t, dir, "writer while a read-only process holds it")
}

// Processes with different LeanKG homes (two users) meet on the project's file.
func TestLockDifferentHomes(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("LEANKG_HOME", t.TempDir())
	mustHold(t, dir)
	t.Setenv("LEANKG_HOME", t.TempDir())
	mustBeHeld(t, dir, "other home")
}
