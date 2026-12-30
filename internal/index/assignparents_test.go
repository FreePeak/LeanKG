package index

import (
	"math/rand/v2"
	"testing"
)

// The parent of an element is, of those that start before it and reach its
// start line, the one that starts last; of equal starts, the first listed.
func TestAssignParentsTakesInnermostContainer(t *testing.T) {
	for seed := range uint64(2000) {
		r := rand.New(rand.NewPCG(seed, 1))
		els := make([]indexedElem, 1+r.IntN(12))
		for i := range els {
			start := 1 + r.IntN(10)
			els[i] = indexedElem{start: start, end: start - 1 + r.IntN(8), parent: -1}
		}
		assignParents(els)
		for i := range els {
			want := -1
			for j := range els {
				if els[j].start < els[i].start && els[j].end >= els[i].start && (want == -1 || els[j].start > els[want].start) {
					want = j
				}
			}
			if els[i].parent != want {
				t.Fatalf("seed %d: parent of %d = %d, want %d (%+v)", seed, i, els[i].parent, want, els)
			}
		}
	}
}

func TestAssignParentsIsLinear(t *testing.T) {
	assertLinear(t, 4000, func(n int) func() {
		els := make([]indexedElem, n)
		for i := range els {
			els[i] = indexedElem{start: i + 1, end: i + 1}
		}
		return func() { assignParents(els) }
	})
}
