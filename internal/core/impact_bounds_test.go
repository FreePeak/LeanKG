package core

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/gitobj/gittest"
)

// A blast radius too large to check every dependent for unresolved callers says
// its possible count is a lower bound. The dependents counted are all of them.
func TestLargeImpactSaysPossibleIsALowerBound(t *testing.T) {
	dir := t.TempDir()
	var src strings.Builder
	src.WriteString("package a\n\ntype T struct{}\n\nfunc Root() {}\n")
	for i := range 250 {
		fmt.Fprintf(&src, "\nfunc (T) M%03d() { Root() }\n", i)
	}
	gittest.WriteFile(t, dir, "a/a.go", src.String())
	gittest.WriteFile(t, dir, "b/b.go", "package b\n\nfunc u() {\n\tunknown().M000()\n\tunknown().M249()\n}\n")
	e := indexedEngine(t, dir)
	res, err := e.Relations(context.Background(), "impact", "a/a.go::Root", 2, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	if res.Total != 250 || res.Partial || len(res.Rows) != 200 || res.Rows[199].Lines == nil || res.Rows[199].Rel != "calls" {
		t.Fatalf("total %d, partial %v, rows %d; want all 250 dependents counted and 200 listed with their lines", res.Total, res.Partial, len(res.Rows))
	}
	if res.PossibleTotal != 1 || !res.PossibleAtLeast {
		t.Fatalf("possible %d, lower bound %v; want the site of one checked dependent, as a lower bound", res.PossibleTotal, res.PossibleAtLeast)
	}
	small, err := e.Relations(context.Background(), "impact", "a/a.go::T.M000", 2, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	if small.PossibleTotal != 1 || small.PossibleAtLeast {
		t.Fatalf("possible %d, lower bound %v; want an exact count", small.PossibleTotal, small.PossibleAtLeast)
	}
	// No site found among the checked dependents is not "none".
	gittest.WriteFile(t, dir, "b/b.go", "package b\n")
	res, err = indexedEngine(t, dir).Relations(context.Background(), "impact", "a/a.go::Root", 2, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	if res.PossibleTotal != 0 || !res.Unverified {
		t.Fatalf("possible %d, unverified %v; want unverified, as not every dependent was checked", res.PossibleTotal, res.Unverified)
	}
}
