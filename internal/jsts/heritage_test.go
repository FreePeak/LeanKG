package jsts

import "testing"

// A name before "=>" binds nothing only where it is proven to be a return type.
func TestHeritageReturnTypeBindsNothing(t *testing.T) {
	for _, src := range []string{
		"const mk = (m: string): Held => make(m)",
		"export const mk = async (m: string): Held => make(m)",
		"const mk = <T>(m: T): Held => make(m)",
		"const mk = (m: string): string | Held => make(m)",
		"const mk = (m: string): Other & Held => make(m)",
		"const is = (x: unknown): x is Held => true",
		"class C { a?: string; make = (): Held => build() }",
		"class C { a = x ? 1 : 2; private make = async (): Held => build() }",
		"function f(make = (): Held => build()) {}",
		"run([1], (n): Held => build(n))",
		"const a = x ? 1 : 2\nexport const mk = (): Held => build()",
		"const a = { make: (o?: string): Held => build(o) }",
	} {
		if h, ok := ReadHeritage(src, false); !ok || h.Rebound["Held"] {
			t.Errorf("a return type is read as a binding: %q", src)
		}
	}
	for _, src := range []string{
		"const f = Held => 1",
		"const f = async Held => 1",
		"f = c ? (1) : Held => 1",
		"const f = c ? (1) : Held => 1",
		"f = c ? g(1) : Held => 1",
		"f = c ? (a) : Held => 1",
		"f = c ? d ? 1 : (2) : Held => 1",
		"f = c ? (d ? 1 : 2) : Held => 1",
		"f = c ? (1) : d ? (2) : Held => 1",
		"g(c ? (1) : Held => 1)",
		"g(0, c ? (1) : Held => 1)",
		"f = { k: c ? (1) : Held => 1 }",
		"f = [c ? x = (1) : Held => 1]",
		"f = c ? a.const && (1) : Held => 1",
		"f = c ?.5 + g(1) : Held => 1",
		"switch (x) { case (1): Held => 1 }",
		"switch (x) { case g((0)), (1): Held => 1 }",
		"f = c ? (1) : a | Held => 1",
		"f = c ? <p>:)</p> && (1) : Held => 1", // a bracket without a partner
	} {
		if h, ok := ReadHeritage(src, false); !ok || !h.Rebound["Held"] {
			t.Errorf("a name that may be a parameter is not read as a binding: %q", src)
		}
	}
}
