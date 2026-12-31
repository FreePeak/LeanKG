package index

import (
	"slices"
	"testing"
)

// TestGoDefinitionsReadNewerSyntax: a composite literal whose type is left out
// (in an argument or a return) and a method with type parameters are valid Go of
// a later release; the file is read in full, not handed to the regex tier.
func TestGoDefinitionsReadNewerSyntax(t *testing.T) {
	src := "package a\n\n" +
		"type Opts struct{ Max int }\n\n" +
		"type Box struct{}\n\n" +
		"func open(o Opts)     {}\n\n" +
		"func defaults() Opts { return {Max: limit()} }\n\n" +
		"func limit() int      { return 1 }\n\n" +
		"func Run(b *Box) {\n\topen({Max: limit()})\n\topen({})\n" +
		"\tmany({}, {}, {}, {}, {}, {}, {}, {}, {},\n\t\t// a comment\n\t\t{}, {}, // another\n\t\t{})\n\tb.Map[int](defaults())\n}\n\n" +
		"func (b *Box) Map[T any](v Opts) T { var z T; return z }\n\n" +
		"type Tail struct {\n\tmax int\n}\n"
	defs, seeds, _, _, _, _, err := goDefinitions([]byte(src), nil)
	if err != nil {
		t.Fatalf("goDefinitions: %v", err)
	}
	if last := defs[len(defs)-1]; last.Name != "Tail" {
		t.Errorf("the declaration after the literals is lost: last is %q", last.Name)
	}
	got := map[string][]string{}
	for i, d := range defs {
		for _, s := range seeds[i] {
			if s.Call {
				got[d.Name] = append(got[d.Name], s.Name)
			}
		}
	}
	for _, name := range []string{"open", "many", "limit", "defaults", "Map"} {
		if !slices.Contains(got["Run"], name) {
			t.Errorf("Run does not call %s: %v", name, got["Run"])
		}
	}
}
