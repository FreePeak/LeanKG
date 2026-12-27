package core

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/FreePeak/LeanKG/internal/store"
)

type walkStore interface {
	store.Backend
	headReader
}

// contentReads counts the files whose element text was asked for.
type contentReads struct {
	walkStore
	full map[string]bool
}

func (c *contentReads) ElementsInFile(ctx context.Context, path string) ([]store.Element, error) {
	c.full[path] = true
	return c.walkStore.ElementsInFile(ctx, path)
}

// A walk reads names and places; the source text of a file is read only to show
// a line of a listed row.
func TestWalksReadNoContent(t *testing.T) {
	t.Setenv("LEANKG_HOME", t.TempDir())
	dir := t.TempDir()
	for rel, src := range map[string]string{
		"go.mod": "module ex\n\ngo 1.24\n",
		"a/a.go": "package a\n\nfunc Seed() {}\n",
		"b/b.go": "package b\n\nimport \"ex/a\"\n\nfunc One() { a.Seed() }\n",
		"c/c.go": "package c\n\nimport \"ex/b\"\n\nfunc Two() { b.One() }\n",
		"d/d.go": "package d\n\nimport \"ex/c\"\n\nfunc Three() { c.Two() }\n",
	} {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	e := engineAt(t, dir)
	ctx := context.Background()
	if _, err := e.Import(ctx, ImportRequest{Action: "repo", Path: "."}); err != nil {
		t.Fatal(err)
	}
	spy := &contentReads{walkStore: e.st.(walkStore), full: map[string]bool{}}
	e.st = spy
	for _, verb := range []string{"callers", "impact"} {
		clear(spy.full)
		got, err := e.Relations(ctx, verb, "a/a.go::Seed", 3, 1, "")
		if err != nil {
			t.Fatal(err)
		}
		if got.Total != 3 || len(got.Rows) != 1 {
			t.Fatalf("%s: total %d, listed %d; want 3 and 1", verb, got.Total, len(got.Rows))
		}
		if want := map[string]int{"callers": 1, "impact": 0}[verb]; len(spy.full) > want {
			t.Errorf("%s: read the text of %v, want %d file(s) at most", verb, spy.full, want)
		}
	}
}
