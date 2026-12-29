package memory

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/FreePeak/LeanKG/internal/flock"
)

// Two handles on one root stand in for two processes: a rewrite by one must not
// drop the rows the other appends while it runs.
func TestBankRewritesAndAppendsFromTwoHandlesLoseNothing(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	var handles [2]*Memory
	for i := range handles {
		m, err := Open(ctx, dir, false)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = m.Close() })
		handles[i] = m
	}
	const n = 40
	var wg sync.WaitGroup
	for i, m := range handles {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range n {
				id := fmt.Sprintf("h%d-%d", i, j)
				e := Entry{ID: id, Content: "row " + id, Metadata: map[string]any{"document_id": id}}
				if _, err := m.RetainReplacing(ctx, "cc-global", []Entry{e}, []string{id, "h0-0"}[:1+i]); err != nil {
					t.Error(err)
					return
				}
			}
		}()
	}
	wg.Wait()
	rows, total, err := handles[0].List("cc-global", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	// Handle 1 also replaces h0-0 on every write, so that row may be gone.
	if total < 2*n-1 {
		t.Fatalf("rows = %d, want at least %d: %d listed", total, 2*n-1, len(rows))
	}
}

// Another process holding the bank lock must not hang a writer: a session start
// has a few seconds, and a writer that was told to finish its write (no cancel)
// still may not wait for ever to start it.
func TestBankWritersGiveUpOnAHeldLock(t *testing.T) {
	ctx := context.Background()
	m, err := Open(ctx, t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Close() })
	unlock, err := flock.TryLock(filepath.Join(m.Root(), bankLockFile))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(unlock)

	entry := []Entry{{ID: "a", Content: "row"}}
	deadline, cancel := context.WithTimeout(ctx, 10*time.Millisecond)
	defer cancel()
	if _, err := m.RetainReplacing(deadline, "cc-global", entry, nil); !errors.Is(err, flock.ErrHeld) {
		t.Errorf("write with a deadline: %v", err)
	}
	old := bankLockWait
	bankLockWait = 10 * time.Millisecond
	t.Cleanup(func() { bankLockWait = old })
	if _, err := m.RetainReplacing(context.WithoutCancel(ctx), "cc-global", entry, nil); !errors.Is(err, flock.ErrHeld) {
		t.Errorf("write without a deadline: %v", err)
	}
	if _, n, err := m.List("cc-global", 0, 0); err != nil || n != 0 {
		t.Errorf("rows written under a held lock: %d, %v", n, err)
	}
}
