package memory

import (
	"context"
	"fmt"
	"sync"
	"testing"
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
