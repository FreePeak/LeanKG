package core

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
)

// A budget that stops the walk says the depth up to which nothing is missing,
// and how to ask for that.
func TestTraversalCutSaysTheWholeDepth(t *testing.T) {
	res := Relations{Seed: "s", Total: 1, Partial: true, WholeDepth: 2,
		Rows: []Relation{{Symbol: "a.go::f", File: "a.go", Lines: []int{1}, Rel: "calls", Depth: 1}}}
	for _, c := range []struct {
		style CompactStyle
		want  string
	}{
		{CompactStyle{CLI: true}, "cut (traversal budget; whole to depth 2: --depth 2)"},
		{CompactStyle{}, "cut (traversal budget; whole to depth 2: depth=2)"},
	} {
		if out := renderRelations("impact", "s", c.style, res); !strings.Contains(out, c.want) {
			t.Errorf("no %q in\n%s", c.want, out)
		}
	}
}

// A token cut counts per file what it left out, in one line.
func TestTokenCutCountsTheFilesLeftOut(t *testing.T) {
	res := Relations{Seed: "s"}
	for file, n := range []int{30, 20, 10, 4, 3, 2, 1} {
		name := fmt.Sprintf("pkg/f%d.go", file)
		for i := range n {
			res.Rows = append(res.Rows, Relation{Symbol: fmt.Sprintf("%s::g%d", name, i), File: name, Lines: []int{i + 1}, Rel: "calls", Depth: 1})
		}
	}
	res.Total = len(res.Rows)
	style := CompactStyle{CLI: true, maxBytes: 700}
	cut := cutRows("callers", "s", style, res, len(renderRelations("callers", "s", CompactStyle{CLI: true}, res)))
	out := renderRelations("callers", "s", style, cut)
	_, line, found := strings.Cut(out, "left out, by file: ")
	if !found || len(out) > style.maxBytes {
		t.Fatalf("%d bytes:\n%s", len(out), out)
	}
	line, _, _ = strings.Cut(line, "\n")
	left := 0
	for part := range strings.SplitSeq(line, ", ") {
		fields := strings.Fields(part)
		n, err := strconv.Atoi(fields[len(fields)-1])
		if err != nil {
			t.Fatalf("%q in %q", part, line)
		}
		left += n
	}
	if left != res.Total-len(cut.Rows) || !strings.Contains(line, "more files") {
		t.Errorf("%d listed of %d, the line counts %d: %q", len(cut.Rows), res.Total, left, line)
	}
}
