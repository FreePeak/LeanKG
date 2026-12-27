package memory

import (
	"context"
	"testing"
	"time"
)

// TestRecallDoesNotWaitForAWriteTransaction pins that recall reads the last
// committed rows while a bank is being reindexed, instead of queueing behind
// the writer's transaction.
func TestRecallDoesNotWaitForAWriteTransaction(t *testing.T) {
	m := openTest(t)
	if err := m.RetainRaw(context.Background(), "b", []Entry{{ID: "pg", Content: "pgvector stores the vectors"}}); err != nil {
		t.Fatal(err)
	}
	tx, err := m.fts.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(`DELETE FROM memory_fts`); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	got, err := m.Recall(ctx, "b", "vectors", 3)
	if err != nil || len(got) != 1 || got[0].ID != "pg" {
		t.Fatalf("recall during a write = %v, %v; want the committed row", got, err)
	}
}
