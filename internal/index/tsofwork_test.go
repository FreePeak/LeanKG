package index

import (
	"fmt"
	"strings"
	"testing"
)

// TestScriptObjectTagsAreCheckedOnce: an object has one "X.of" per return, and
// each may lead back through another such object. The names resolved follow
// the returns, not their product.
func TestScriptObjectTagsAreCheckedOnce(t *testing.T) {
	const returns = 30
	var b strings.Builder
	b.WriteString("import { Context } from 'effect'\n" +
		"export class Tag extends Context.Service<Tag, {}>()('x') {}\n" +
		"export function mk9() { return { T: Tag } }\n")
	prev := "mk9"
	for _, f := range []string{"mk3", "mk2", "mk1"} {
		fmt.Fprintf(&b, "export function %s(x: number) {\n  const a = %s(x)\n", f, prev)
		for i := range returns {
			fmt.Fprintf(&b, "  if (x === %d) return a.T.of({ T: Tag })\n", i)
		}
		b.WriteString("  return a.T.of({ T: Tag })\n}\n")
		prev = f
	}
	b.WriteString("export function run() { const r = mk1(1); r.T() }\n")
	src := []byte(b.String())
	fe, err := extractFileAs(t.Context(), "a.ts", src, "ts")
	if err != nil {
		t.Fatal(err)
	}
	p := newTSProject(func(string) ([]byte, bool) { return src, true }, map[string]string{"a.ts": "ts"})
	p.link(&fe)
	// Each of the 3 x returns uses is a lookup, which resolves the chains of
	// each of the three objects once: not their product, returns cubed a use.
	if limit := (3*returns + 3) * (3*returns + 3); p.ofChecks == 0 || p.ofChecks > limit {
		t.Fatalf("resolved %d names around objects, want 1 to %d", p.ofChecks, limit)
	}
}
