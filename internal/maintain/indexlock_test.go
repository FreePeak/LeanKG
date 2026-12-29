package maintain

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/FreePeak/LeanKG/internal/flock"
	"github.com/FreePeak/LeanKG/internal/store"
)

// An index run in flight looks like garbage to the sweep (an edge whose target
// is deleted and not yet rewritten), so a pass leaves a locked project alone.
func TestFleetPassSkipsAProjectBeingIndexed(t *testing.T) {
	st, dir := openStore(t), t.TempDir()
	ctx := context.Background()
	if err := st.UpsertRelationships(ctx, []store.Relationship{{Source: "a::A", Target: "b::B", RelType: "calls"}}); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, ".leankg"), 0o755); err != nil {
		t.Fatal(err)
	}
	onePass := func() int {
		t.Helper()
		pctx, cancel := context.WithCancel(ctx)
		closed := make(chan struct{})
		done := RunFleet(pctx, func() []Target {
			return []Target{{Store: st, Dir: dir, Close: func() { close(closed) }}}
		}, Options{}, time.Hour, 0)
		<-closed
		cancel()
		<-done
		n, err := st.RelationshipCount(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}

	unlock, err := flock.TryLock(filepath.Join(dir, ".leankg", "index.lock"))
	if err != nil {
		t.Fatal(err)
	}
	if n := onePass(); n != 1 {
		t.Fatalf("relationships after a pass over a locked project = %d, want 1", n)
	}
	unlock()
	if n := onePass(); n != 0 {
		t.Fatalf("relationships after a pass over the released project = %d, want 0", n)
	}
}
