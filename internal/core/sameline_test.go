package core_test

import (
	"context"
	"testing"

	"github.com/FreePeak/LeanKG/internal/core"
)

// A certain row on a line says nothing of another use on that line: the answer
// keeps the possible place, so it does not pass as complete without it.
func TestPossibleUseOnTheLineOfACertainRow(t *testing.T) {
	const class = "export class C { n() {} }\nexport const x = new C();\n"
	cases := []struct {
		name, verb, symbol, site string
		files                    map[string]string
	}{
		{"another declaration", "callers", "a.ts::C.n", "a.ts:3", map[string]string{
			"a.ts": class + "export function f(q?: any) { if (q) { var C = 2 as any; } x.n(); } export function h() { x.n(); }\n",
		}},
		{"one declaration", "callers", "a.ts::C.n", "a.ts:3", map[string]string{
			"a.ts": class + "export function f(q: any) { x.n(); q.n(); }\n",
		}},
		{"callees, another name", "callees", "a.ts::f", "a.ts:3", map[string]string{
			"a.ts": class + "export function f(q: any) { x.n(); q.other(); }\nexport function other() {}\n",
		}},
		{"callees, the same name", "callees", "a.ts::f", "a.ts:3", map[string]string{
			"a.ts": class + "export function f(q: any) { x.n(); q.n(); }\n",
		}},
		{"a handed function", "callers", "a.ts::target", "a.ts:2", map[string]string{
			"a.ts": "export function target() {}\nexport function run(cb: any) { target(); cb(); }\nexport function go() { run(target); }\n",
		}},
		{"go, one declaration", "callers", "a.go::S.Run", "a.go:4", map[string]string{
			"go.mod": "module m\n\ngo 1.22\n",
			"a.go":   "package m\n\ntype S struct{}\nfunc f(s S, q Unknown) { s.Run(); q.Run() }\n\nfunc (S) Run() {}\n",
		}},
		{"go, another declaration", "callers", "a.go::S.Run", "a.go:4", map[string]string{
			"go.mod": "module m\n\ngo 1.22\n",
			"a.go":   "package m\n\ntype S struct{}\nfunc f(q Unknown) { q.Run() }; func h(s S) { s.Run() }\n\nfunc (S) Run() {}\n",
		}},
		{"go callees", "callees", "a.go::f", "a.go:4", map[string]string{
			"go.mod": "module m\n\ngo 1.22\n",
			"a.go":   "package m\n\ntype S struct{}\nfunc f(s S, q Unknown) { s.Run(); q.Run() }\n\nfunc (S) Run() {}\n",
		}},
		{"go field", "callers", "a.go::S.n", "a.go:4", map[string]string{
			"go.mod": "module m\n\ngo 1.22\n",
			"a.go":   "package m\n\ntype S struct{ n int }\nfunc f(s S, q Unknown) int { return s.n + q.n }\n",
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := core.WithFields(engineOver(t, c.files), core.FieldUses)
			got, err := e.Relations(context.Background(), c.verb, c.symbol, 0, 0, "")
			if err != nil {
				t.Fatal(err)
			}
			if got.PossibleTotal == 0 && !got.Unverified {
				t.Errorf("answered complete without the second use of %s: rows %v", c.site, got.Rows)
			}
		})
	}
}
