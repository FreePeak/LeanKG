package core

import (
	"context"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/store"
)

// An upgraded store holds no code until it is indexed again, so a code
// question is refused and never answered with nothing.
func TestAnUpgradedStoreIsNotAnsweredFromUntilItIsIndexed(t *testing.T) {
	ctx := context.Background()
	st, err := store.OpenBackend(ctx, store.OpenOptions{ProjectDir: t.TempDir(), DBPath: t.TempDir() + "/s.db", Mode: store.RW})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err := st.KVSet(ctx, store.IndexKVNamespace, store.IncompleteKVKey, "rebuild"); err != nil {
		t.Fatal(err)
	}
	e := New(st, Options{})
	defer e.Close()
	_, errQuery := e.Query(ctx, QueryRequest{Action: "callers", Query: "F"})
	_, errRelations := e.Relations(ctx, "callers", "F", 1, 10, "")
	for _, err := range []error{errQuery, errRelations} {
		if err == nil || !strings.Contains(err.Error(), "being rebuilt") {
			t.Errorf("answer of a store being rebuilt: %v", err)
		}
	}
	if err := store.SetIndexIncomplete(ctx, st, false); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Query(ctx, QueryRequest{Action: "search", Query: "F"}); err != nil {
		t.Errorf("after the index: %v", err)
	}
}
