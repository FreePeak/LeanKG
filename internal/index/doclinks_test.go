package index_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/FreePeak/LeanKG/internal/docindex"
	"github.com/FreePeak/LeanKG/internal/graph"
	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/store"
)

const docLinkCode = "package pkg\n\nfunc A() {}\n"

// writeDocLinkTree writes the files of one fixture under root, keyed by their
// root-relative paths.
func writeDocLinkTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, body := range files {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func openDocLinkStore(t *testing.T) store.Backend {
	t.Helper()
	st, err := store.OpenBackend(context.Background(), store.OpenOptions{DBPath: filepath.Join(t.TempDir(), "leankg.db"), Mode: store.RW})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	return st
}

// documentsEdges returns the documents edges of the store as "source -> target".
func documentsEdges(t *testing.T, st store.Backend) []string {
	t.Helper()
	rels, err := st.RelationshipsAll(context.Background(), 0)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, r := range rels {
		if r.RelType == "documents" {
			out = append(out, r.Source+" -> "+r.Target)
		}
	}
	return out
}

func TestDocumentsEdgeFromSectionToLinkedFile(t *testing.T) {
	root := t.TempDir()
	writeDocLinkTree(t, root, map[string]string{
		"docs/guide.md": "# Guide\nintro\n\n## Setup\nSee [the code](../pkg/a.go) for details.\n",
		"pkg/a.go":      docLinkCode,
	})
	st := openDocLinkStore(t)
	if _, err := index.IndexDir(context.Background(), st, root); err != nil {
		t.Fatal(err)
	}
	want := []string{"docs/guide.md::Setup -> pkg/a.go"}
	if got := documentsEdges(t, st); !slices.Equal(got, want) {
		t.Fatalf("documents edges = %q, want %q", got, want)
	}
}

func TestDocumentsEdgeSkipsExternalAnchorAndMissingTargets(t *testing.T) {
	root := t.TempDir()
	writeDocLinkTree(t, root, map[string]string{
		"docs/guide.md": "# Guide\n## Links\n[web](https://example.com/a.go) [top](#links) [gone](../pkg/missing.go)\n[[../pkg/missing]]\n",
		"pkg/a.go":      docLinkCode,
	})
	st := openDocLinkStore(t)
	if _, err := index.IndexDir(context.Background(), st, root); err != nil {
		t.Fatal(err)
	}
	if got := documentsEdges(t, st); len(got) != 0 {
		t.Fatalf("documents edges = %q, want none", got)
	}
}

func TestDocumentsEdgeDroppedWhenLinkRemoved(t *testing.T) {
	root := t.TempDir()
	writeDocLinkTree(t, root, map[string]string{
		"docs/guide.md": "# Guide\n## Setup\nSee [the code](../pkg/a.go).\n",
		"pkg/a.go":      docLinkCode,
	})
	st := openDocLinkStore(t)
	ctx := context.Background()
	if _, err := index.IndexDir(ctx, st, root); err != nil {
		t.Fatal(err)
	}
	if got := documentsEdges(t, st); len(got) != 1 {
		t.Fatalf("before the edit: documents edges = %q, want one", got)
	}
	writeDocLinkTree(t, root, map[string]string{"docs/guide.md": "# Guide\n## Setup\nno link any more\n"})
	if _, err := index.IndexDir(ctx, st, root); err != nil {
		t.Fatal(err)
	}
	if got := documentsEdges(t, st); len(got) != 0 {
		t.Fatalf("after the link is removed: documents edges = %q, want none", got)
	}
}

func TestDocumentsEdgeFromWikilink(t *testing.T) {
	root := t.TempDir()
	writeDocLinkTree(t, root, map[string]string{
		"docs/guide.md": "# Guide\n## Setup\nSee [[../pkg/a.go]].\n",
		"pkg/a.go":      docLinkCode,
	})
	st := openDocLinkStore(t)
	if _, err := index.IndexDir(context.Background(), st, root); err != nil {
		t.Fatal(err)
	}
	want := []string{"docs/guide.md::Setup -> pkg/a.go"}
	if got := documentsEdges(t, st); !slices.Equal(got, want) {
		t.Fatalf("documents edges = %q, want %q", got, want)
	}
}

// The impact of a code file lists the doc section that links to it: graph.Impact
// follows every edge type, so the documents edge is part of the blast radius.
func TestImpactOfLinkedFileListsDocSection(t *testing.T) {
	root := t.TempDir()
	writeDocLinkTree(t, root, map[string]string{
		"docs/guide.md": "# Guide\n## Setup\nSee [the code](../pkg/a.go).\n",
		"pkg/a.go":      docLinkCode,
	})
	st := openDocLinkStore(t)
	ctx := context.Background()
	if _, err := index.IndexDir(ctx, st, root); err != nil {
		t.Fatal(err)
	}
	hits, _, err := graph.Impact(ctx, st, "pkg/a.go", 1)
	if err != nil {
		t.Fatal(err)
	}
	var qns []string
	for _, h := range hits {
		qns = append(qns, h.QN)
	}
	if !slices.Contains(qns, "docs/guide.md::Setup") {
		t.Fatalf("impact of pkg/a.go = %q, want it to list docs/guide.md::Setup", qns)
	}
}

// internal/docindex is the second markdown producer: its section rows are keyed
// rel#slug. pkg/a.go is recorded as indexed by a code index run.
func TestDocindexDocumentsEdge(t *testing.T) {
	root := t.TempDir()
	writeDocLinkTree(t, root, map[string]string{
		"docs/guide.md": "# Guide\n## Setup\nSee [the code](../pkg/a.go).\n",
	})
	st := openDocLinkStore(t)
	ctx := context.Background()
	if err := st.UpsertFiles(ctx, []store.FileRecord{{Path: "pkg/a.go", ContentHash: "git:test"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := docindex.IndexDocsUnder(ctx, st, root, filepath.Join(root, "docs")); err != nil {
		t.Fatal(err)
	}
	want := []string{"docs/guide.md#setup -> pkg/a.go"}
	if got := documentsEdges(t, st); !slices.Equal(got, want) {
		t.Fatalf("documents edges = %q, want %q", got, want)
	}
}

// A link inside a fenced code block (backticks or tildes) is sample text, not a
// reference: only the link outside the fences draws an edge.
func TestDocumentsEdgeIgnoresLinksInFencedCode(t *testing.T) {
	root := t.TempDir()
	writeDocLinkTree(t, root, map[string]string{
		"docs/guide.md": "# Guide\n## Setup\n```md\n[a](../pkg/a.go)\n```\n~~~\n[[../pkg/b.go]]\n~~~\n",
		"docs/real.md":  "# Real\n## Setup\n```\n[a](../pkg/a.go)\n```\nSee [b](../pkg/b.go).\n",
		"pkg/a.go":      docLinkCode,
		"pkg/b.go":      docLinkCode,
	})
	st := openDocLinkStore(t)
	if _, err := index.IndexDir(context.Background(), st, root); err != nil {
		t.Fatal(err)
	}
	want := []string{"docs/real.md::Setup -> pkg/b.go"}
	if got := documentsEdges(t, st); !slices.Equal(got, want) {
		t.Fatalf("documents edges = %q, want %q", got, want)
	}
}
