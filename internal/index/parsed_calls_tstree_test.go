//go:build tstree

package index

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// A call is read from the parse tree, so neither the clip of an element's text
// nor an edge cap loses it, it carries its line, and a name that is only
// declared or quoted is no call.
func TestCallsComeFromTheParseTree(t *testing.T) {
	var long strings.Builder
	long.WriteString("class B {\n    void far(A a) {\n")
	for i := range 45 {
		fmt.Fprintf(&long, "        word%02d();\n", i)
	}
	for range 400 {
		long.WriteString("        int filler = 1 + 1 + 1;\n")
	}
	long.WriteString("        a.reload();\n    }\n}\n")
	var words strings.Builder
	words.WriteString("class W {\n")
	for i := range 45 {
		fmt.Fprintf(&words, "    void word%02d() {}\n", i)
	}
	words.WriteString("}\n")

	ctx := context.Background()
	st, dir := openIndexStore(t), t.TempDir()
	putFiles(t, dir, map[string]string{
		"A.java": "class A {\n    void reload() {}\n}\n",
		"B.java": long.String(),
		"C.java": "class C {\n    void near(C c) {\n        log(\"reload\");\n    }\n\n    void other() {\n        int reload = 1;\n    }\n}\n",
		"W.java": words.String(),
	})
	indexTree(t, st, dir)
	rels, err := st.RelationshipsAll(ctx, 1_000_000)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range rels {
		if r.RelType == "calls" && r.Target == "A.java::A.reload" {
			got = append(got, fmt.Sprintf("%s %v", r.Source, r.Metadata["line"]))
		}
	}
	slices.Sort(got)
	if want := []string{"B.java::B.far 448"}; !slices.Equal(got, want) {
		t.Fatalf("callers = %q, want %q", got, want)
	}
}
