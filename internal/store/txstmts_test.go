package store

import (
	"context"
	"path/filepath"
	"testing"
)

// A batch compiles each statement once, however many rows it writes.
func TestPreparedTxCompilesAStatementOnce(t *testing.T) {
	ctx := context.Background()
	st, err := openSQLite(ctx, filepath.Join(t.TempDir(), "s.db"), RW)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	tx, err := st.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	w := prepared(tx)
	for _, target := range []string{"b", "c", "d"} {
		if err := insertRelationshipTx(ctx, w, "p", Relationship{Source: "a", Target: target, RelType: "calls"}); err != nil {
			t.Fatal(err)
		}
	}
	if len(w.stmts) != 1 {
		t.Errorf("statements compiled = %d, want 1", len(w.stmts))
	}
}
