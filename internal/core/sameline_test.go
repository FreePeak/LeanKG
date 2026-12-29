package core_test

import (
	"context"
	"testing"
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
		{"callees, another name", "callees", "a.ts::f", "a.ts:3", map[string]string{
			"a.ts": class + "export function f(q: any) { x.n(); q.other(); }\nexport function other() {}\n",
		}},
		{"callees, the same name", "callees", "a.ts::f", "a.ts:3", map[string]string{
			"a.ts": class + "export function f(q: any) { x.n(); q.n(); }\n",
		}},
		{"a handed function", "callers", "a.ts::target", "a.ts:2", map[string]string{
			"a.ts": "export function target() {}\nexport function run(cb: any) { cb(); } export function hit() { target(); }\nexport function go() { run(target); }\n",
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := engineOver(t, c.files)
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

// The row of one declaration lists its line: an open use there adds no place.
func TestOpenUseAtAListedPlaceIsListed(t *testing.T) {
	e := engineOver(t, map[string]string{
		"a.ts": "export class C { n() {} }\nexport const x = new C();\nexport function f(q: any) { x.n(); q.n(); }\n",
	})
	got, err := e.Relations(context.Background(), "callers", "a.ts::C.n", 0, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Rows) != 1 || got.PossibleTotal != 0 || got.Unverified {
		t.Errorf("rows %v possible %v unverified %v, want the one row, complete", got.Rows, got.Possible, got.Unverified)
	}
}
