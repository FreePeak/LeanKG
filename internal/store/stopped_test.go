package store

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// The reason file sits in a folder a repository can write: only a regular file
// is read, and only its start.
func TestStoppedReasonReadsOnlyTheStartOfARegularFile(t *testing.T) {
	st, err := OpenBackend(context.Background(), OpenOptions{DBPath: filepath.Join(t.TempDir(), "s.db"), Mode: RW})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	path := st.(stopNoted).stopNotePath()
	noteStop(st, "why")
	if got := StoppedReason(st); got != "why" {
		t.Errorf("a regular file: %q", got)
	}
	if err := os.WriteFile(path, bytes.Repeat([]byte("x"), 3*stopNoteMax), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := len(StoppedReason(st)); got != stopNoteMax {
		t.Errorf("a long file: %d bytes read", got)
	}
	other := filepath.Join(t.TempDir(), "other")
	if err := os.WriteFile(other, []byte("not the reason\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ClearStopped(st)
	if err := os.Symlink(other, path); err != nil {
		t.Skipf("no symlinks: %v", err)
	}
	if got := StoppedReason(st); got != "" {
		t.Errorf("a link: %q", got)
	}
	ClearStopped(st)
	if err := exec.Command("mkfifo", path).Run(); err != nil {
		t.Skipf("no mkfifo: %v", err)
	}
	read := make(chan string, 1)
	go func() { read <- StoppedReason(st) }()
	select {
	case got := <-read:
		if got != "" {
			t.Errorf("a FIFO: %q", got)
		}
	case <-time.After(5 * time.Second):
		t.Error("a FIFO: the read blocks")
		if w, err := os.OpenFile(path, os.O_WRONLY, 0); err == nil {
			_ = w.Close() // let the reader end
		}
	}
}

// A link at the reason file's path is replaced, never written through.
func TestStopNoterDoesNotWriteThroughALink(t *testing.T) {
	st, err := OpenBackend(context.Background(), OpenOptions{DBPath: filepath.Join(t.TempDir(), "s.db"), Mode: RW})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	victim := filepath.Join(t.TempDir(), "victim")
	if err := os.WriteFile(victim, []byte("keep\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(victim, st.(stopNoted).stopNotePath()); err != nil {
		t.Skipf("no symlinks: %v", err)
	}
	noteStop(st, "why")
	if got, err := os.ReadFile(victim); err != nil || string(got) != "keep\n" {
		t.Errorf("the link's target was written: %q %v", got, err)
	}
	if got := StoppedReason(st); got != "why" {
		t.Errorf("the reason: %q", got)
	}
}

func noteStop(st Backend, reason string) {
	s := st.(*Store)
	stopNoter(s.path, s.stopNotePath())(reason)
}

// The run goes on while a process that is ending writes its reason, and must
// not clear it.
func TestClearStoppedWaitsWhileTheReasonIsKept(t *testing.T) {
	st, err := OpenBackend(context.Background(), OpenOptions{DBPath: filepath.Join(t.TempDir(), "s.db"), Mode: RW})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	release := KeepStopNotes()
	noteStop(st, "why")
	cleared := make(chan struct{})
	go func() { ClearStopped(st); close(cleared) }()
	select {
	case <-cleared:
		t.Error("the reason was cleared while it was kept")
	case <-time.After(100 * time.Millisecond):
	}
	release()
	<-cleared
}

// A run ended before it opened its store leaves the reason where the store
// opened later looks for it.
func TestStopNoterAtWritesBeforeTheStoreExists(t *testing.T) {
	o := OpenOptions{ProjectDir: t.TempDir(), DBPath: filepath.Join(t.TempDir(), "new", "s.db"), Mode: RW}
	StopNoterAt(o)("why")
	st, err := OpenBackend(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if got := StoppedReason(st); got != "why" {
		t.Errorf("the reason: %q", got)
	}
}
