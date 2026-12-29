package core_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/core"
)

// A "var" is hoisted out of a brace only when the brace is known to be a plain
// statement block. Every other brace ends the hoisting, as a function body does:
// V declares a name that a module imports, so a leak hides the import from the
// whole module, and an instance, so a leak makes another function's call sure.
func TestScriptVarStaysInUnrecognisedBrace(t *testing.T) {
	const v = "var helper = 1; var y = new B()"
	forms := []string{
		`export class A { "k"() { V } }`,
		`export class A { 42(o) { V } }`,
		`export class A { [Symbol.iterator]() { V } }`,
		`export class A { static "s"() { V } }`,
		`export class A { async "t"() { V } }`,
		`const o = { get [k]() { V } }`,
		`const o = { set [k](w) { V } }`,
		`const o = { [k]() { V } }`,
		`export class A { *"g"() { V } }`,
		`export class A { static async *[k]() { V } }`,
		`export class A { "r"(): { a: number } { V } }`,
		"export class A { \"r\"(): void\n{ V } }",
		"export class A\n{\n  \"k\"()\n  {\n    V\n  }\n}",
		`const o = { "q"() { V } }`,
		`on({ q: 1, 7() { V } })`,
		`const K = class { "x"() { V } }`,
		`export class A { @dec("{") "d"() { V } }`,
		`export class A { /* } { */ "c"() { V } }`,
		"export class A { \"t\"() { const s = `}{${1}`; V } }",
		`export class A { "re"() { const r = /[{}]/; V } }`,
		`export class A{"m"(){var helper=1;var y=new B()}}`,
		"export class A extends mixin(C)\n{ \"k\"() { V } }",
		`export class A { "gen"<T>(a: T) { V } }`,
		`export class A { f = { "k"() { V } } }`,
		`export class A { "o"() { if (a) { V } } }`,
		`export class A { [k](a = {}) { try { V } finally {} } }`,
		`const o = { *[Symbol.asyncIterator]() { for (;;) { V } } }`,
		`export default { data() { return { [k]() { V } } } }`,
		`export class A { #p() { V } }`,
		"export class A { \"k\"() { go()\n { V } } }",
		"export class A { \"k\"(): Promise<void>\n{ V } }",
		`export class A { "c"() {} catch(e) { V } }`,
		`on({ catch(e) { V } })`,
		`export class A { if(a) { V } }`,
	}
	files := map[string]string{"h.ts": "export function helper() {}\n", "b.ts": "export class B { m() {} }\n"}
	for i, form := range forms {
		files[fmt.Sprintf("u%d.ts", i)] = "import { helper } from './h'\nimport { B } from './b'\n" +
			strings.ReplaceAll(form, "V", v) + fmt.Sprintf("\nexport function keep%d() { helper() }\nexport function other%d() { y.m() }\n", i, i)
	}
	e := indexed(t, files)
	helper := compactText(t, e, core.QueryRequest{Action: "callers", Query: "h.ts::helper", Limit: 200})
	method := compactText(t, e, core.QueryRequest{Action: "callers", Query: "b.ts::B.m", Limit: 200})
	for i, form := range forms {
		if !strings.Contains(helper, fmt.Sprintf(" keep%d calls", i)) {
			t.Errorf("form %d: import hidden by a leaked var: %q", i, form)
		}
		if strings.Contains(method, fmt.Sprintf(" other%d calls", i)) {
			t.Errorf("form %d: certain through a leaked var: %q", i, form)
		}
	}
	if t.Failed() {
		t.Logf("%s\n%s", helper, method)
	}
}

// The braces that are known statement blocks still hold no "var" of their own.
func TestScriptVarLeavesStatementBlock(t *testing.T) {
	forms := []string{
		`do { var x = o } while (o)`,
		`try {} catch (e) { var x = e }`,
		`try {} catch { var x = o }`,
		`try {} finally { var x = o }`,
		`for await (const k of o) { var x = k }`,
		`with (o) { var x = 1 }`,
		`go(); { var x = o }`,
		`if (o) { { var x = o } }`,
		"function g() {}\n  { var x = o }",
		"o.a.go()\n  { var x = o }",
		`switch (o) { case f(o.a): { var x = o } }`,
		`if (o) x2(); else if (o.b) { var x = o }`,
		`if (o) { if (o.a) {} { var x = o } }`,
	}
	files := map[string]string{"f.ts": "export function x() {}\n"}
	for i, form := range forms {
		files[fmt.Sprintf("u%d.ts", i)] = "import { x } from './f'\n" + fmt.Sprintf("export function b%d(o: any) {\n  %s\n  x()\n}\n", i, form)
	}
	text := compactText(t, indexed(t, files), core.QueryRequest{Action: "callers", Query: "f.ts::x", Limit: 200})
	for i, form := range forms {
		if strings.Contains(text, fmt.Sprintf(" b%d calls", i)) {
			t.Errorf("form %d: certain past a block var: %q", i, form)
		}
	}
	if t.Failed() {
		t.Log(text)
	}
}
