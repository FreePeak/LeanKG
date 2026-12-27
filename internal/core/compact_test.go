package core

import (
	"strings"
	"testing"
)

// Sites listed as possible do not make an unverified answer a whole one.
func TestCompactFooterKeepsNotVerifiedBesidePossibleSites(t *testing.T) {
	res := Relations{Possible: []string{"a.java:1 | go();"}, PossibleTotal: 1, Unverified: true}
	if out := renderRelations("callers", "a.java::go", CompactStyle{}, res); !strings.Contains(out, "possible=1, not verified;") {
		t.Fatalf("output = %q", out)
	}
}

// The limit counts listed lines, as the JSON answer counts sites.
func TestLimitLinesCountsLines(t *testing.T) {
	rows := []Relation{{Lines: []int{1, 2}, Source: []string{"a", "b"}}, {Lines: []int{3, 4}, Source: []string{"c", "d"}}, {Lines: []int{5}}}
	kept, total, cut := limitLines(rows, 3)
	if len(kept) != 2 || total != 5 || !cut || len(kept[1].Lines) != 1 || len(kept[1].Source) != 1 {
		t.Fatalf("kept %v total %d cut %v", kept, total, cut)
	}
}

// No caller of a method that a framework calls is not a complete "none".
func TestRenderRelationsOfAFrameworkMethod(t *testing.T) {
	res := Relations{Seed: "a.ts::A.tick", Note: "the framework calls it through @Cron of @nestjs/schedule", ByFramework: true}
	out := renderRelations("callers", "a.ts::A.tick", CompactStyle{}, res)
	if !strings.Contains(out, "@Cron") || !strings.Contains(out, ": 0, not verified;") {
		t.Errorf("rendered %q", out)
	}
}

// A row with no line writes its path, so that it cannot read as a short row.
func TestRenderImpactRows(t *testing.T) {
	res := Relations{Seed: "s", Total: 5, Rows: []Relation{
		{File: "a/a.go", Lines: []int{3}, Symbol: "a/a.go::one", Rel: "calls", Depth: 1},
		{File: "a/a.go", Lines: []int{9}, Symbol: "a/a.go::two", Rel: "references", Depth: 1},
		{File: "a/a.go", Symbol: "a/a.go::unplaced", Rel: "calls", Depth: 1},
		{File: "a/a.go", Lines: []int{12}, Symbol: "a/a.go::far", Rel: "calls", Depth: 2},
		{File: "b/b.go", Lines: []int{4}, Symbol: "b/b.go::x", Rel: "calls", Depth: 2, Doubt: "name"},
	}}
	want := "a/a.go:3 one\n:9 two references\na/a.go unplaced\n:12 far d2\nb/b.go:4 x d2 ?name\n"
	if out := renderRelations("impact", "s", CompactStyle{}, res); !strings.HasPrefix(out, want) {
		t.Errorf("rendered:\n%s", out)
	}
}
