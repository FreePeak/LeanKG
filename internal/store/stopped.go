package store

import (
	"io"
	"log"
	"os"
	"strings"
	"sync"

	"github.com/FreePeak/LeanKG/internal/envfile"
	"github.com/FreePeak/LeanKG/internal/leankghome"
)

// Why the last index run of a project was ended from outside the run (the
// memory limit). It is a file beside the SQLite store, not a row: the process
// that writes it is exiting, may hold the store's write lock itself or may not
// have opened the store yet. A store of another engine records nothing.
type stopNoted interface{ stopNotePath() string }

// stopNoteMax is how much of the reason file is read.
const stopNoteMax = 4 << 10

// stopNotes orders clearing a reason against a process that is ending.
var stopNotes sync.Mutex

func stopNoteFile(db, project string) string { return db + ".stopped-" + project }

func (s *Store) stopNotePath() string { return stopNoteFile(s.path, s.project) }

// StopNoterAt returns what records why a run on the store o names was ended. It
// needs no open store: a run can be ended while it opens one. A failed write is
// logged and nothing else: the reason was already given to the caller.
func StopNoterAt(o OpenOptions) func(reason string) {
	if o.Engine != "" && o.Engine != EngineSQLite {
		return func(string) {}
	}
	db := o.sqliteFile()
	return stopNoter(db, stopNoteFile(db, ProjectID(o.ProjectDir)))
}

func stopNoter(db, path string) func(reason string) {
	return func(reason string) {
		// The store may not exist yet; without its file, status calls the
		// project never indexed and does not look for a reason.
		err := leankghome.PrepareDatabase(db)
		if err == nil {
			// The folder can be a repository's: a link there is replaced, not followed.
			err = envfile.WriteAtomic(path, reason+"\n", 0o600)
		}
		if err != nil {
			log.Printf("index: the reason could not be recorded: %v", err)
		}
	}
}

// KeepStopNotes holds back ClearStopped until release is called. A process that
// is being ended for a reason never calls it: its run goes on while the reason
// is written and must not clear it.
func KeepStopNotes() (release func()) {
	stopNotes.Lock()
	return stopNotes.Unlock
}

// StoppedReason is the reason recorded for the last run on st, or "".
func StoppedReason(st any) string {
	p, ok := st.(stopNoted)
	if !ok {
		return ""
	}
	// The folder can be a repository's: a link or a FIFO there is not a reason.
	path := p.stopNotePath()
	if info, err := os.Lstat(path); err != nil || !info.Mode().IsRegular() {
		return ""
	}
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, stopNoteMax))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// ClearStopped forgets the reason: a new run is the last one now.
func ClearStopped(st any) {
	if p, ok := st.(stopNoted); ok {
		stopNotes.Lock()
		defer stopNotes.Unlock()
		_ = os.Remove(p.stopNotePath())
	}
}
