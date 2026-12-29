package core_test

import (
	"context"
	"strings"
	"testing"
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
