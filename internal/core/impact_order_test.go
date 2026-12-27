package core

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/FreePeak/LeanKG/internal/store"
)

// An impact row may leave its path to the row before it, so the rows of one
// file stay together within a depth, an implements edge or not.
func TestImpactRowsOfOneFileAreAdjacent(t *testing.T) {
	dir := t.TempDir()
	for name, src := range map[string]string{
		"go.mod": "module ex\n\ngo 1.24\n",
		"a.go":   "package p\n\nfunc Target() {}\n\nfunc one() {}\n\nfunc use() { Target() }\n",
		"b.go":   "package p\n\nfunc two() {}\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	e := indexedEngine(t, dir)
	ctx := context.Background()
	if err := e.st.UpsertRelationships(ctx, []store.Relationship{
		{Source: "a.go::one", Target: "a.go::Target", RelType: relImplements, Confidence: 1},
		{Source: "b.go::two", Target: "a.go::Target", RelType: relImplements, Confidence: 1},
	}); err != nil {
		t.Fatal(err)
	}
	res, err := e.Relations(ctx, "impact", "a.go::Target", 1, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	var files []string
	for _, r := range res.Rows {
		files = append(files, r.File)
	}
	if len(files) != 3 || files[0] != "a.go" || files[1] != "a.go" || files[2] != "b.go" {
		t.Errorf("files = %v", files)
	}
}
