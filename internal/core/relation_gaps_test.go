package core_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/core"
	"github.com/FreePeak/LeanKG/internal/graph"
	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/store"
)

// gapsEngine indexes a module whose calls reach Engine.Answer through a method's
// multiple results, a field of a constructed value and an untyped range value.
func gapsEngine(t *testing.T) *core.Engine {
	t.Helper()
	dir := t.TempDir()
	for name, src := range map[string]string{
		"go.mod": "module ex\n",
		"a/a.go": "package a\n\ntype Engine struct{}\n\nfunc (e *Engine) Answer() int { return 1 }\n",
		"b/b.go": `package b

import "ex/a"

type Server struct{ e *a.Engine }

func (s *Server) engineFor() (*a.Engine, func(), error) { return s.e, nil, nil }

func (s *Server) handle() {
	eng, release, err := s.engineFor()
	_, _ = release, err
	eng.Answer()
}

type fix struct{ e *a.Engine }

func newFix() *fix { return &fix{} }

func viaField() {
	f := newFix()
	f.e.Answer()
}

func untyped(m map[string]*a.Engine) {
	for _, v := range wrap(m) {
		v.Answer()
	}
}
`,
	} {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	st, err := store.OpenBackend(ctx, store.OpenOptions{DBPath: filepath.Join(dir, ".leankg", "leankg.db"), Mode: store.RW})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := index.IndexDir(ctx, st, dir); err != nil {
		t.Fatal(err)
	}
	e := core.New(st, core.Options{ProjectDir: dir})
	t.Cleanup(e.Close)
	return e
}

func TestCallersThroughMethodResultsAndUnresolvedSites(t *testing.T) {
	out, err := gapsEngine(t).Query(context.Background(), core.QueryRequest{Action: "callers", Query: "a/a.go::Engine.Answer"})
	if err != nil {
		t.Fatal(err)
	}
	got := fmt.Sprint(out["callers"])
	if want := "[b/b.go::Server.handle b/b.go::viaField]"; got != want {
		t.Errorf("callers = %s, want %s", got, want)
	}
	if got := fmt.Sprint(out["possible_callers"]); got != "[b/b.go:26 | v.Answer()]" {
		t.Errorf("possible_callers = %s, want [b/b.go:26 | v.Answer()]", got)
	}
}

func TestImpactOfAFile(t *testing.T) {
	e := gapsEngine(t)
	ctx := context.Background()
	out, err := e.Query(ctx, core.QueryRequest{Action: "impact", Query: "a/a.go", Args: map[string]any{"depth": 1}})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	hits, _ := out["impact"].([]graph.Hit)
	for _, h := range hits {
		got = append(got, h.QN)
	}
	for _, want := range []string{"b/b.go::Server.handle", "b/b.go::viaField"} {
		if !slices.Contains(got, want) {
			t.Errorf("impact of a/a.go = %v, missing %s", got, want)
		}
	}
	if out["seeds_used"] != 2 {
		t.Errorf("seeds_used = %v, want 2", out["seeds_used"])
	}
	rel, err := e.Relations(ctx, "impact", "a/a.go", 1, 0, "")
	if err != nil || rel.Total != len(got) {
		t.Errorf("Relations impact = %d rows (err %v), want %d", rel.Total, err, len(got))
	}

	miss, err := e.Query(ctx, core.QueryRequest{Action: "impact", Query: "a/nope.go"})
	if err != nil {
		t.Fatal(err)
	}
	if g := fmt.Sprint(miss["guidance"]); !strings.Contains(g, "file not in the index") {
		t.Errorf("unknown file guidance = %q", g)
	}
	if _, err := e.Relations(ctx, "impact", "a/nope.go", 1, 0, ""); err == nil || !strings.Contains(err.Error(), "file not in the index") {
		t.Errorf("unknown file Relations err = %v", err)
	}
}
