package index

import (
	"context"
	"testing"
)

// TestGoPartialTreeKeepsParsedDeclarations: a file with one broken function keeps
// the syntax tree's reading of the rest (seeded calls, so a word in a string is
// no call) and still lists every declaration the regex tier would find.
func TestGoPartialTreeKeepsParsedDeclarations(t *testing.T) {
	src := "package a\n\n" +
		"func First() {\n\thelper(\"ghost()\")\n}\n\n" +
		"func helper(s string) {}\n\n" +
		"func ghost() {}\n\n" +
		"func Broken() {\n\tx := foo(\n}\n\n" +
		"func After() {\n\thelper(\"\")\n}\n\n" +
		"type Tail struct{}\n\n" +
		"func (t *Tail) Last() {}\n"
	fe, err := extractUnguarded(context.Background(), "a.go", []byte(src), "go")
	if err != nil || fe.fallbackErr == nil {
		t.Fatalf("err = %v, fallbackErr = %v", err, fe.fallbackErr)
	}
	els := map[string]indexedElem{}
	for _, e := range fe.elements {
		els[e.name] = e
	}
	for _, name := range []string{"First", "helper", "ghost", "Broken", "After", "Tail", "Last"} {
		if _, ok := els[name]; !ok {
			t.Errorf("%s is missing", name)
		}
	}
	first := els["First"]
	if !first.seeded || len(first.seeds) != 1 || first.seeds[0].Name != "helper" {
		t.Errorf("First: seeded = %v, seeds = %+v; want the one call of helper", first.seeded, first.seeds)
	}
	if b := els["Broken"]; b.end >= els["After"].start {
		t.Errorf("Broken (%d-%d) swallows After (line %d)", b.start, b.end, els["After"].start)
	}
}
