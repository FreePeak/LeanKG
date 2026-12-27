package flock

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestAcquireWithoutWaitReportsTheCallersBusyError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.lock")
	release, err := Lock(path)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	busy := errors.New("busy")
	if _, err := Acquire(path, false, busy); !errors.Is(err, busy) {
		t.Errorf("Acquire = %v, want the busy error", err)
	}
}
