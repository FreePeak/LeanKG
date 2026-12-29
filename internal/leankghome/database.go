package leankghome

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// What LeanKG keeps holds the source, the memory and the calls of the projects
// it reads, so what it creates is its owner's alone: directories 0700, database
// files 0600. SQLite gives the -wal and -shm files the mode of the database.
const (
	DirMode  fs.FileMode = 0o700
	fileMode fs.FileMode = 0o600
)

// BusyTimeout bounds how long an opener waits for another process's lock.
const BusyTimeout = 10 * time.Second

// PrepareDatabase is what a writer does before it opens the SQLite database at
// path: it makes the directory and the file, private, and tightens what an
// older release left readable where LeanKG owns it. A reader never calls it.
func PrepareDatabase(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), DirMode); err != nil {
		return fmt.Errorf("create the directory of %s: %w", path, err)
	}
	if err := createFile(path); err != nil {
		return err
	}
	tighten(path)
	return nil
}

// createMu keeps every other writer in this process away from a new database
// file until createFile has closed it: closing a descriptor drops all POSIX
// locks the process holds on that file, SQLite's included.
var createMu sync.Mutex

// createFile makes an empty database file before SQLite would make it 0644. An
// existing file is never opened here (see createMu).
func createFile(path string) error {
	createMu.Lock()
	defer createMu.Unlock()
	if _, err := os.Stat(path); err == nil {
		return nil
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDONLY, fileMode)
	if err != nil {
		return fmt.Errorf("create %s: %w", path, err)
	}
	return f.Close()
}

// tighten takes group and other access away from a database that LeanKG owns,
// with its -wal and -shm: one directly in its home, or in the memory tree
// there. A database anywhere else, in a project directory or a path the user
// chose, keeps its mode. The default home directory is LeanKG's too; a folder
// named by LEANKG_HOME is the user's.
//
// Best effort: a file another user owns cannot be changed and is left as it is.
func tighten(path string) {
	home, herr := filepath.Abs(Dir())
	abs, perr := filepath.Abs(path)
	if herr != nil || perr != nil {
		return
	}
	rel, err := filepath.Rel(home, abs)
	if err != nil || (filepath.Dir(rel) != "." && !strings.HasPrefix(rel, "memory"+string(filepath.Separator))) {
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

// EnableWAL puts the database into WAL mode, which is a no-op when it already
// is. The switch itself needs the file alone and SQLite does not apply
// busy_timeout to it, so processes that open a new database at the same moment
// get SQLITE_BUSY at once; they retry for as long as busy_timeout would wait.
func EnableWAL(ctx context.Context, db *sql.DB) error {
	ctx, cancel := context.WithTimeout(ctx, BusyTimeout)
	defer cancel()
	for {
		_, err := db.ExecContext(ctx, "PRAGMA journal_mode = WAL")
		if err == nil {
			return nil
		}
		if !IsBusy(err) {
			return fmt.Errorf("enable WAL: %w", err)
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("enable WAL: %w: %w", ctx.Err(), err)
		case <-time.After(10 * time.Millisecond):
		}
	}
}

// IsBusy reports whether err is SQLite refusing because another connection
// holds a lock it needs. It matches the message, which every SQLITE_BUSY code
// shares; only the primary code also carries the name.
func IsBusy(err error) bool {
	return err != nil && strings.Contains(err.Error(), "database is locked")
}
