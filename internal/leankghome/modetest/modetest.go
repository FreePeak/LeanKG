// Package modetest checks the file modes LeanKG creates.
package modetest

import (
	"io/fs"
	"os"
	"syscall"
	"testing"
)

// PermissiveUmask hides no mode bit for the rest of the test, so that a mode
// seen afterwards is the one LeanKG asked for.
func PermissiveUmask(t testing.TB) {
	t.Helper()
	old := syscall.Umask(0)
	t.Cleanup(func() { syscall.Umask(old) })
}

// Want fails t for every path that does not have the mode.
func Want(t testing.TB, mode fs.FileMode, paths ...string) {
	t.Helper()
	for _, p := range paths {
		fi, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		if got := fi.Mode().Perm(); got != mode {
			t.Errorf("%s has mode %o, want %o", p, got, mode)
		}
	}
}

// Database is a database and the two files WAL keeps beside it while it is open.
func Database(path string) []string { return []string{path, path + "-wal", path + "-shm"} }

// Loosen gives a database the mode SQLite would have left it with in a release
// that did not choose one.
func Loosen(t testing.TB, path string) {
	t.Helper()
	for _, p := range Database(path) {
		if err := os.Chmod(p, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
