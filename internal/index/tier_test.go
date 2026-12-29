package index

import (
	"context"
	"strings"
	"testing"
)

// The two builds read different definitions from the same files, so a store
// indexed by one is extracted again by the other.
func TestTheOtherBuildsStoreIsExtractedAgain(t *testing.T) {
	ctx := context.Background()
	st, dir := openIndexStore(t), t.TempDir()
	putFiles(t, dir, map[string]string{"A.java": "class A {\n    void f() {\n    }\n}\n"})
	indexTree(t, st, dir)
	defs, _, err := tsExtract(ctx, []byte("class A {}"), "java")
	if err != nil {
		t.Fatal(err)
	}
	tree := len(defs) > 0
	own := kvValue(t, st, extractorKVKey)
	other := strings.TrimSuffix(own, "+tstree")
	if !tree {
		other += "+tstree"
	}
	if strings.HasSuffix(own, "+tstree") != tree || other == own {
		t.Fatalf("recorded version %q does not name the build (tree-sitter %v)", own, tree)
	}
	if err := st.KVSet(ctx, rootKVNamespace, extractorKVKey, other); err != nil {
		t.Fatal(err)
	}
	res, err := IndexDir(ctx, st, dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := kvValue(t, st, extractorKVKey); res.Files != 1 || got != own {
		t.Fatalf("files extracted = %d, version = %q; want 1, %q", res.Files, got, own)
	}
}
