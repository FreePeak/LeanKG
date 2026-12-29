package jsts

import (
	"slices"
	"testing"
)

// The values of a class's fields are recorded as written, so that two parses of
// one file give the same File.
func TestFieldValuesInOrder(t *testing.T) {
	src := "class A {\n\tb = makeB()\n\tc = makeC()\n\td = makeD()\n\te = makeE()\n\trun() { this.b.go(); this.c.go(); this.d.go(); this.e.go() }\n}\n"
	for range 20 {
		var got []int32
		for _, r := range Parse([]byte(src), false, true).Refs {
			if r.Name == "go" {
				got = append(got, r.Bind.Made)
			}
		}
		if !slices.Equal(got, []int32{1, 2, 3, 4}) {
			t.Fatalf("field values %v, want in the order written", got)
		}
	}
}
