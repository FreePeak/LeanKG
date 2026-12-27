package store

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"github.com/FreePeak/LeanKG/internal/leankghome"
)

// The store holds the source of the projects it indexes, so what this package
// creates is its owner's alone: directories 0700, database files 0600. SQLite
// gives the -wal and -shm files the mode of the database.
const (
	storeDirMode  fs.FileMode = 0o700
	storeFileMode fs.FileMode = 0o600
)

// createMu keeps every other read-write open in this process away from a new
// database file until createStoreFile has closed it: closing a descriptor
// drops all POSIX locks the process holds on that file, SQLite's included.
var createMu sync.Mutex

// createStoreFile makes an empty database file before SQLite would make it
// 0644. An existing file is never opened here (see createMu).
func createStoreFile(path string) error {
	createMu.Lock()
	defer createMu.Unlock()
	if _, err := os.Stat(path); err == nil {
		return nil
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDONLY, storeFileMode)
	if err != nil {
		return fmt.Errorf("store: create %s: %w", path, err)
	}
	return f.Close()
}

// tightenOwnStore takes group and other access away from a store that an older
// release made, where LeanKG owns it: the database directly in LeanKG's home,
// with its -wal and -shm. A store anywhere else, in a project directory or a
// path the user chose, keeps its mode. The default home directory is LeanKG's
// too; a folder named by LEANKG_HOME is the user's.
//
// Best effort: a file another user owns cannot be changed and is left as it is.
func tightenOwnStore(path string) {
	home, herr := filepath.Abs(leankghome.Dir())
	dir, derr := filepath.Abs(filepath.Dir(path))
	if herr != nil || derr != nil || dir != home {
		return
	}
	for _, p := range []string{path, path + "-wal", path + "-shm"} {
		ownerOnly(p)
	}
	if os.Getenv("LEANKG_HOME") == "" {
		ownerOnly(home)
	}
}

// ownerOnly clears the group and other bits of path. A symlink is left alone:
// what it points at is somewhere the user chose.
func ownerOnly(path string) {
	fi, err := os.Lstat(path)
	if err != nil || fi.Mode()&fs.ModeSymlink != 0 {
		return
	}
	if perm := fi.Mode().Perm(); perm&0o077 != 0 {
		_ = os.Chmod(path, perm&0o700)
	}
}
