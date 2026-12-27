package core

import (
	"strings"
	"testing"
)

// Sites listed as possible do not make an unverified answer a whole one.
func TestCompactFooterKeepsNotVerifiedBesidePossibleSites(t *testing.T) {
	res := Relations{Possible: []string{"a.java:1 | go();"}, PossibleTotal: 1, Unverified: true}
	if out := renderRelations("callers", "a.java::go", CompactStyle{}, res); !strings.Contains(out, "1 possible, receiver not resolved, not verified;") {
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
