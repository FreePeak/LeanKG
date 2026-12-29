package store

import (
	"io"
	"log"
	"os"
	"strings"

	"github.com/FreePeak/LeanKG/internal/envfile"
)

// Why the last index run of a project was ended from outside the run (the
// memory limit). It is a file beside the SQLite store, not a row: the process
// that writes it is exiting and may hold the store's write lock itself. A
// store of another engine records nothing.
type stopNoted interface{ stopNotePath() string }

// stopNoteMax is how much of the reason file is read.
const stopNoteMax = 4 << 10

func (s *Store) stopNotePath() string { return s.path + ".stopped-" + s.project }

// StopNoter returns what records why a run on st was ended. A failed write is
// logged and nothing else: the reason was already given to the caller.
func StopNoter(st any) func(reason string) {
	p, ok := st.(stopNoted)
	if !ok {
		return func(string) {}
	}
	path := p.stopNotePath()
	return func(reason string) {
		// The folder can be a repository's: a link there is replaced, not followed.
		if err := envfile.WriteAtomic(path, reason+"\n", 0o600); err != nil {
			log.Printf("index: the reason could not be recorded: %v", err)
		}
	}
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
		_ = os.Remove(p.stopNotePath())
	}
}
