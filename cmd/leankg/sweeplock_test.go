package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/flock"
	"github.com/FreePeak/LeanKG/internal/store"
)

// gc and vacuum sweep like the maintenance fleet, so they wait for the index
// lock and, past their bound, fail naming its file without deleting anything.
func TestSweepVerbsRefuseWhileTheIndexLockIsHeld(t *testing.T) {
	ctx := context.Background()
	prev := sweepLockWait
	sweepLockWait = 0
	t.Cleanup(func() { sweepLockWait = prev })
	for name, verb := range map[string]func(context.Context, []string) error{"gc": cmdGC, "vacuum": cmdVacuum} {
		t.Run(name, func(t *testing.T) {
			dir := writeSourceTree(t, 1)
			st, err := openStore(ctx, dir, "", store.RW)
			if err != nil {
				t.Fatal(err)
			}
			defer st.Close()
			if err := st.Migrate(ctx); err != nil {
				t.Fatal(err)
			}
			if err := st.UpsertRelationships(ctx, []store.Relationship{{Source: "a::A", Target: "b::B", RelType: "calls"}}); err != nil {
				t.Fatal(err)
			}
			lock := filepath.Join(dir, ".leankg", "index.lock")
			unlock, err := flock.TryLock(lock)
			if err != nil {
				t.Fatal(err)
			}
			defer unlock()

			err = verb(ctx, []string{dir})
			if err == nil || !strings.Contains(err.Error(), lock) {
				t.Fatalf("%s while the lock is held = %v, want an error naming %s", name, err, lock)
			}
			if n, err := st.RelationshipCount(ctx); err != nil || n != 1 {
				t.Fatalf("relationships after a refused %s = %d (%v), want 1", name, n, err)
			}
			unlock()
			if err := verb(ctx, []string{dir}); err != nil {
				t.Fatal(err)
			}
			if n, err := st.RelationshipCount(ctx); err != nil || n != 0 {
				t.Fatalf("relationships after %s = %d (%v), want 0", name, n, err)
			}
		})
	}
}
