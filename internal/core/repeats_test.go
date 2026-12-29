package core_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/core"
)

// A qualified name that several declarations of a file share is as ambiguous as
// the short name: each is answered, and "(1)" names the first alone.
func TestQualifiedNameOfSeveralDeclarations(t *testing.T) {
	e := engineOver(t, map[string]string{
		"a.ts": "export function f() {\n  const g = () => 0;\n  class C { n() {} }\n  return 1;\n}\n" +
			"export const g = (q: any) => q;\nexport class C { n() {} }\n",
		"u.ts": "import { g, C } from './a'\nexport function u() { new C().n(); return g(1); }\n",
		"o.ts": "export function o(a: string): void\nexport function o(a: number): void\nexport function o(a: any) {}\n",
	})
	for symbol, want := range map[string]int{
		"a.ts::g": 2, "g": 2, "a.ts::C.n": 2, "C.n": 2,
		"a.ts::g (2)": 1, "a.ts::g (1)": 1, "o.ts::o": 1, "o": 1,
	} {
		got, err := e.Relations(context.Background(), "callers", symbol, 0, 0, "")
		if err != nil {
			t.Errorf("%s: %v", symbol, err)
			continue
		}
		if n := max(len(got.Groups), 1); n != want {
			t.Errorf("%s: answered %d symbols, want %d", symbol, n, want)
		}
		if want == 1 && strings.HasSuffix(symbol, "(1)") && got.Seed != strings.TrimSuffix(symbol, " (1)") {
			t.Errorf("%s: answered %s", symbol, got.Seed)
		}
	}
}

// Every verb that takes the short name's ambiguity takes the qualified name's:
// impact answers each, context and path answer the first and name the others.
// Kind does not matter: a local function and an exported constant share a name.
func TestSharedQualifiedNameInEveryVerb(t *testing.T) {
	e := engineOver(t, map[string]string{
		"a.ts": "export function f() {\n  const g = () => 0;\n  const K = () => 0;\n  return g() + K();\n}\n" +
			"export const g = (q: any) => q;\nexport const K = [1, 2];\n",
		"u.ts": "import { g, K } from './a'\nexport function u() { return g(K[0]); }\n",
	})
	for _, verb := range []string{"callers", "impact"} {
		for _, symbol := range []string{"a.ts::g", "a.ts::K"} {
			text := compactText(t, e, core.QueryRequest{Action: verb, Query: symbol})
			if !strings.Contains(text, "u.ts") || !strings.Contains(text, symbol+" (2)") {
				t.Errorf("%s %s answers one declaration only:\n%s", verb, symbol, text)
			}
		}
	}
	for _, req := range []core.QueryRequest{
		{Action: "context", Query: "a.ts::g"},
		{Action: "context", Query: "a.ts::K"},
		{Action: "path", Query: "a.ts::g", Args: map[string]any{"to": "a.ts::f"}},
	} {
		got, err := e.Query(context.Background(), req)
		if err != nil {
			t.Fatalf("%+v: %v", req, err)
		}
		if said, _ := got["guidance"].(string); !strings.Contains(said, req.Query+" (2)") {
			t.Errorf("%s %s does not name the other declaration: %q", req.Action, req.Query, said)
		}
	}
}

// Twelve overloads asked by their qualified name are listed as the short name
// lists them, not answered one by one past its limit.
func TestOverloadsByQualifiedName(t *testing.T) {
	var java strings.Builder
	java.WriteString("class A {\n")
	for i := range 12 {
		fmt.Fprintf(&java, "  void f(int a%s) {}\n", strings.Repeat(", int x", i))
	}
	java.WriteString("  void use() { f(1); }\n}\n")
	e := engineOver(t, map[string]string{"A.java": java.String()})
	short := compactText(t, e, core.QueryRequest{Action: "callers", Query: "f"})
	name := "A.java::f"
	if strings.Contains(short, "A.java::A.f") { // as the tree-sitter tier names it
		name = "A.java::A.f"
	}
	qualified := compactText(t, e, core.QueryRequest{Action: "callers", Query: name})
	// The same list under the longer name, in another order.
	lines := func(text, name string) []string {
		return slices.Sorted(slices.Values(strings.Split(strings.ReplaceAll(strings.ReplaceAll(text, "match "+name+";", "match it;"), "of "+name+":", "of it:"), "\n")))
	}
	if !strings.Contains(short, "ambiguous: 12") || !slices.Equal(lines(short, "f"), lines(qualified, name)) {
		t.Errorf("short name:\n%s\nqualified name:\n%s", short, qualified)
	}
}
