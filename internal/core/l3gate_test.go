package core

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/FreePeak/LeanKG/internal/embed"
	"github.com/FreePeak/LeanKG/internal/ontology"
	"github.com/FreePeak/LeanKG/internal/store"
)

// countingEmbedder records how many times the provider embeds a query, so a
// test can prove the Noul L3 gate prevented a semantic call.
type countingEmbedder struct {
	embed.Provider
	n atomic.Int64
}

func (c *countingEmbedder) Embed(ctx context.Context, kind embed.TextKind, texts []string) ([][]float32, error) {
	if kind == embed.Query {
		c.n.Add(1)
	}
	return c.Provider.Embed(ctx, kind, texts)
}

// TestWeakOntologyMatchKeepsSemantic pins the ladder after an ontology
// import: a node that shares one word with the question (match score 0.25)
// must not switch the semantic rung off. Importing an ontology used to take
// semantic search from 39 of 40 English questions to 0 of 40.
func TestWeakOntologyMatchKeepsSemantic(t *testing.T) {
	ctx := context.Background()
	e, _ := newEngine(t)
	code := []store.Element{
		{QualifiedName: "pkg/a.go::Alpha", ElementType: "function", Name: "Alpha", FilePath: "pkg/a.go", Language: "go", Content: "func Alpha() {}"},
	}
	if err := e.st.UpsertElements(ctx, code); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	e.projectDir = dir
	yaml := "workflows:\n  - id: payments\n    name: Payments\n    description: handles a refund against the card network\n"
	if err := os.WriteFile(filepath.Join(dir, "workflows.yaml"), []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Import(ctx, ImportRequest{Action: "ontology", Path: dir}); err != nil {
		t.Fatal(err)
	}
	// The import takes the inventory snapshot, so a clean tree is not stale.
	if got := store.Freshness(ctx, e.st, 1); got != store.FreshnessFresh {
		t.Fatalf("freshness after ontology import = %q, want fresh", got)
	}
	p := embed.Deterministic(16)
	if _, err := embed.Run(ctx, e.st, p, "full"); err != nil {
		t.Fatal(err)
	}
	counter := &countingEmbedder{Provider: p}
	e.embedder = counter

	// Both routes to L3: the prose route, and the identifier route after L1
	// and L2 miss.
	for _, q := range []string{"how does refund settle overnight", "zzz_refund_settle"} {
		before := counter.n.Load()
		out, err := e.Query(ctx, QueryRequest{Query: q})
		if err != nil {
			t.Fatal(err)
		}
		if counter.n.Load() == before {
			t.Fatalf("%q: semantic search skipped: %v", q, out["retrieval"])
		}
	}
}

// TestL3GateAllowsSemanticWhenConfidenceIsZero pins the no-ontology path: a
// prose question takes L3.
func TestL3GateAllowsSemanticWhenConfidenceIsZero(t *testing.T) {
	e, _ := newEngine(t)
	els := []store.Element{
		{QualifiedName: "pkg/w.go::Widget", ElementType: "function", Name: "Widget", FilePath: "pkg/w.go", Language: "go",
			Content: "// Widget draws the frame\nfunc Widget() {}"},
	}
	if err := e.st.UpsertElements(context.Background(), els); err != nil {
		t.Fatal(err)
	}
	p := embed.Deterministic(16)
	if _, err := embed.Run(context.Background(), e.st, p, "full"); err != nil {
		t.Fatal(err)
	}
	counter := &countingEmbedder{Provider: p}
	e.embedder = counter

	out, err := e.Query(context.Background(), QueryRequest{Query: "how does the widget frame get drawn"})
	if err != nil {
		t.Fatal(err)
	}
	if n := counter.n.Load(); n == 0 {
		t.Fatal("embedder never called — a prose question must take L3")
	}
	r := out["retrieval"].(map[string]any)
	if r["rung"] != "L3" {
		// L2 is acceptable only when L3 is unreachable; with a wired embedder
		// and conf==0 the prose path must take L3.
		t.Fatalf("rung = %v, want L3 (embedder wired, prose query); reason=%v", r["rung"], r["reason"])
	}
}

// ScoreLevel's band boundaries.
func TestScoreLevelBoundaries(t *testing.T) {
	if got := ontology.ScoreLevel(0.25); got != ontology.MatchNone {
		t.Errorf("ScoreLevel(0.25) = %v, want MatchNone", got)
	}
	if got := ontology.ScoreLevel(0.299); got != ontology.MatchNone {
		t.Errorf("ScoreLevel(0.299) = %v, want MatchNone", got)
	}
	if got := ontology.ScoreLevel(ontology.MinConfidence); got != ontology.MatchPartial {
		t.Errorf("ScoreLevel(MinConfidence) = %v, want MatchPartial", got)
	}
	if got := ontology.ScoreLevel(0.3); got != ontology.MatchPartial {
		t.Errorf("ScoreLevel(0.3) = %v, want MatchPartial", got)
	}
}
