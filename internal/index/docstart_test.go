package index

import (
	"strings"
	"testing"
)

// Declarations that start with "@" form one run of annotation lines, and every
// one of them looks above the same run for its doc comment.
func TestDocCommentAboveAnnotationRunIsLinear(t *testing.T) {
	assertLinear(t, 2000, func(n int) func() {
		lines := strings.Split(strings.Repeat("@interface A\n", n), "\n")
		return func() {
			docStart := docCommentStarts(lines)
			for s := 1; s <= n; s++ {
				docStart(s, "java")
			}
		}
	})
}

// One finder answers for every line of a file, whatever it answered before.
func TestDocCommentStartsRemembersRuns(t *testing.T) {
	lines := []string{"x */", "@E", "class W", "// one", "// two", "@A", "@B", "class X", "", "/*", " * three", " */", "@C", "class Y"}
	want := []int{1, 2, 3, 4, 4, 4, 4, 4, 9, 10, 11, 12, 10, 10}
	docStart := docCommentStarts(lines)
	for range 2 {
		for i := len(lines); i >= 1; i-- {
			if got := docStart(i, "java"); got != want[i-1] {
				t.Errorf("docStart(%d) = %d, want %d", i, got, want[i-1])
			}
		}
	}
}
