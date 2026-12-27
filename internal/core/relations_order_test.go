package core

import (
	"context"
	"reflect"
	"testing"

	"github.com/FreePeak/LeanKG/internal/gitobj/gittest"
)

// A caller reached through two callers, by a call of one and a use of the other
// as a value, is reported as a call, the same way on every run.
func TestCallersAtDepthAreDeterministic(t *testing.T) {
	dir := t.TempDir()
	gittest.WriteFile(t, dir, "a/a.go", "package a\n\nfunc T() {}\n\nfunc A() { T() }\n\nfunc B() { T() }\n\nfunc X() {\n\tA()\n\tf := B\n\t_ = f\n}\n")
	e := indexedEngine(t, dir)
	var first []Relation
	for i := range 40 {
		res, err := e.Relations(context.Background(), "callers", "a/a.go::T", 2, 0, "")
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			first = res.Rows
			if len(first) != 3 || first[2].Symbol != "a/a.go::X" || first[2].Rel != "calls" || len(first[2].Lines) != 2 {
				t.Fatalf("rows = %+v; want A, B and then X, calling on 2 lines", first)
			}
		}
		if !reflect.DeepEqual(res.Rows, first) {
			t.Fatalf("run %d: rows = %+v; first run %+v", i, res.Rows, first)
		}
	}
}
