package store

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
)

// Two projects index into one shared store at the same time: a transaction that
// reads before it writes waits for the other writer instead of failing with
// SQLITE_BUSY.
func TestTwoProjectsWriteTheSharedStoreConcurrently(t *testing.T) {
	ctx := context.Background()
	db := filepath.Join(t.TempDir(), "shared.db")
	var stores []Backend
	for range 2 {
		st, err := OpenBackend(ctx, OpenOptions{ProjectDir: t.TempDir(), DBPath: db, Mode: RW})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = st.Close() })
		if err := st.Migrate(ctx); err != nil {
			t.Fatal(err)
		}
		if err := st.UpsertElements(ctx, []Element{{QualifiedName: "a::A", Name: "A", ElementType: "function", FilePath: "a", Language: "go"}}); err != nil {
			t.Fatal(err)
		}
		stores = append(stores, st)
	}
	var wg sync.WaitGroup
	for _, st := range stores {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range 100 {
				// A changed confidence makes the call write after it reads.
				rel := []Relationship{{Source: "a::A", Target: "x", RelType: "calls", Confidence: float64(i%2+1) / 4}}
				if err := st.ReplaceFileRelationships(ctx, "a", []string{"calls"}, rel); err != nil {
					t.Error(err)
					return
				}
			}
		}()
	}
	wg.Wait()
}
