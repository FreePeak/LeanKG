package core_test

import (
	"fmt"
	"regexp"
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
		`with (o) { V }`,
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

// A "var" in a block belongs to its function: it hides the import from every
// use there.
func TestScriptBlockVarHidesImport(t *testing.T) {
	for name, block := range map[string]string{
		"if":       "if (o) { var x = o }",
		"pattern":  "if (o) { var {x} = o }",
		"try":      "try { var x = o } catch (e) {}",
		"for":      "for (const k of o) { var x = k }",
		"else":     "if (!o) {} else { var x = o }",
		"nested":   "while (o) { switch (o.k) { default: break } if (o) { var x = o; break } }",
		"case":     "switch (o) { case 1: { var x = o } }",
		"default":  "switch (o) { default: { var x = o } }",
		"label":    "out: { var x = o }",
		"bare":     "if (o) {}\n  { var x = o }",
		"no semi":  "o.go()\n  { var x = o }",
		"case ?:":  "switch (o) { case o ? 1 : 2: { var x = o } }",
		"nullish":  "switch (o) { case o?.k ?? 1: { var x = o } }",
		"after ?:": "switch (o) { case 1: o = o ? 1 : 2; { var x = o } }",
	} {
		t.Run(name, func(t *testing.T) {
			e := indexed(t, map[string]string{
				"f.ts":   "export function x() {}\n",
				"use.ts": "import { x } from './f'\nexport function b(o: any) {\n  " + block + "\n  x()\n}\n",
			})
			if text := compactText(t, e, core.QueryRequest{Action: "callers", Query: "f.ts::x"}); strings.Contains(text, " b calls") {
				t.Errorf("certain caller:\n%s", text)
			}
		})
	}
}

// A "var" in the body of a function or a namespace stays there.
func TestScriptVarStaysInItsFunction(t *testing.T) {
	for name, block := range map[string]string{
		"function":      "function g() { var x = o }",
		"return type":   "function g(): { k: number } { var x = o; return x }",
		"arrow":         "const g = () => { var x = o }",
		"short arrow":   "o.map(k => { var x = k })",
		"async arrow":   "o.map(async (k: any): Promise<void> => { var x = k })",
		"expression":    "o.on(function () { var x = o })",
		"method":        "class K { run() { var x = o } }",
		"object method": "const k = { run() { var x = o } }",
		"static block":  "class K { static { var x = 1 } }",
		"accessor":      "class K { get v(): number { var x = 1; return x } }",
	} {
		t.Run(name, func(t *testing.T) {
			e := indexed(t, map[string]string{
				"f.ts":   "export function x() {}\n",
				"use.ts": "import { x } from './f'\nexport function a(o: any) {\n  " + block + "\n  x()\n}\n",
			})
			if text := compactText(t, e, core.QueryRequest{Action: "callers", Query: "f.ts::x"}); !strings.Contains(text, " a calls") {
				t.Errorf("lost the caller:\n%s", text)
			}
		})
	}
}

const tsTwoShapes = "export class A { m() {} }\nexport class B { m() {} }\n"

// possibleOnly asks who calls each of the methods: none may name a caller, and
// none may leave the use out of its count.
func possibleOnly(t *testing.T, use string, methods ...string) {
	t.Helper()
	e := indexed(t, map[string]string{"m.ts": tsTwoShapes, "use.ts": "import { A, B } from './m'\n" + use})
	for _, method := range methods {
		text := compactText(t, e, core.QueryRequest{Action: "callers", Query: "m.ts::" + method})
		if strings.Contains(text, " a calls") || !strings.Contains(text, "possible=1") {
			t.Errorf("%s:\n%s", method, text)
		}
	}
}

// Outside its block a "var" is sure to hold an instance only when nothing else
// declares the name with another value or writes it.
func TestScriptBlockVarOfTwoValues(t *testing.T) {
	for name, body := range map[string]string{
		"redeclared":       "var x = new A(); if (c) { var x = new B() }",
		"two blocks":       "if (c) { var x = new A() } else { var x = new B() }",
		"set again":        "if (c) { var x = new A() } x = new B()",
		"set to a value":   "if (c) { var x = new A() } x = make()",
		"coalesced":        "if (c) { var x = new A() } x ??= new B()",
		"handed to assign": "if (c) { var x = new A() } Object.assign(x, make())",
		"then a function":  "var x = new A(); if (c) { var x = function () {} }",
		"after a function": "var x = function () {}; if (c) { var x = new A() }",
		"then a value":     "var x = new A(); if (c) { var x = make() }",
		"after a value":    "var x = make(); if (c) { var x = new A() }",
		"then an object":   "var x = new A(); if (c) { var x = { m() {} } }",
	} {
		t.Run(name, func(t *testing.T) {
			possibleOnly(t, "declare function make(): any\nexport function a(c: boolean) {\n  "+body+"\n  x.m()\n}\n", "A.m")
		})
	}
}

// Inside its block a "var" is what the block gave it, whatever else the function
// does with the name; outside, one of a single class stays of it.
func TestScriptBlockVarOfOneValue(t *testing.T) {
	for name, body := range map[string]string{
		"alone":         "if (c) { var x = new A() } x.m()",
		"both blocks":   "if (c) { var x = new A() } else { var x = new A() } x.m()",
		"used inside":   "if (c) { var x = new A(); x.m(); x = null }",
		"other outside": "var x = new B(); if (c) { var x = new A(); x.m() }",
	} {
		t.Run(name, func(t *testing.T) {
			e := indexed(t, map[string]string{
				"m.ts":   tsTwoShapes,
				"use.ts": "import { A, B } from './m'\nexport function a(c: boolean) {\n  " + body + "\n}\n",
			})
			if text := compactText(t, e, core.QueryRequest{Action: "callers", Query: "m.ts::A.m"}); !strings.Contains(text, " a calls") {
				t.Errorf("lost the caller:\n%s", text)
			}
		})
	}
}

// certainFrom reports that the answer has a certain row of the file.
func certainFrom(text, file string) bool {
	return regexp.MustCompile(`(^|\n)` + regexp.QuoteMeta(file) + `:[\d,]+ \S+ calls`).MatchString(text)
}

// A block "var" that declares a parameter again gives it an instance only where
// the block runs.
func TestScriptBlockVarOfParameter(t *testing.T) {
	const set = "if (!x) { var x = new B() } x.m()"
	forms := []struct {
		code    string
		certain bool
	}{
		{"function f(x) { SET }", false},
		{"const f = (x) => { SET }", false},
		{"class K { run(x) { SET } }", false},
		{"const o = { run(x) { SET } }", false},
		{"async function* f(a, x) { for (;;) { var x = new B(); break } x.m() }", false},
		{"function f({ a }, x = 1) { try { var x = new B() } catch {} x.m() }", false},
		{"function f(x: A) { SET }", false},
		{"function f(...x) { SET }", false},
		{"function f(x?) { switch (o) { case 1: var x = new B() } x.m() }", false},
		{"class K { set v(x) { SET } }", false},
		{"function f({ x }) { SET }", false},
		{"const f = async (x): Promise<void> => { SET }", false},
		{"function f(x) { if (!x) { var x = make() } x.m() }\nfunction make() { return new B() }", false},
		{"function f(x) { var x = new B(); x.m() }", true},
		{"function f(x) { if (!x) { var x = new B(); x.m() } }", true},
		{"function f(x: B) { SET }", true},
		{"function f(y) { if (!y) { var x = new B() } x.m() }", true},
		{"function g(x) {}\nfunction f() { if (o) { var x = new B() } x.m() }", true},
	}
	files := map[string]string{"m.ts": tsTwoShapes}
	for i, f := range forms {
		files[fmt.Sprintf("u%d.ts", i)] = "import { A, B } from './m'\n" + strings.ReplaceAll(f.code, "SET", set) + "\n"
	}
	text := compactText(t, indexed(t, files), core.QueryRequest{Action: "callers", Query: "m.ts::B.m", Limit: 200})
	for i, f := range forms {
		if certainFrom(text, fmt.Sprintf("u%d.ts", i)) != f.certain {
			t.Errorf("form %d %q: want certain %v", i, f.code, f.certain)
		}
	}
	if t.Failed() {
		t.Log(text)
	}
}

// An object in a function stays an object: a "var" in one of its methods is not
// one of the function. The ":" of a "? :" is no label and ends no "case".
func TestScriptVarStaysInAnObject(t *testing.T) {
	const v = "var helper = 1; var y = new B()"
	forms := []string{
		"switch (o) { case 1: reg(o ? 2 : { with(p) { V } }) }",
		"switch (o) { case 1: reg(o ? 2 : { with(p)\n{ V } }) }",
		"switch (o) { case o ? 1 : 2: x = o ? y : { with(p)\n{ V } } }",
		"x = o ? q.default : { with(p)\n{ V } }",
	}
	files := map[string]string{"h.ts": "export function helper() {}\n", "b.ts": "export class B { m() {} }\n"}
	for i, form := range forms {
		files[fmt.Sprintf("u%d.ts", i)] = "import { helper } from './h'\nimport { B } from './b'\n" +
			"export function a(o: any) {\n  " + strings.ReplaceAll(form, "V", v) + "\n  helper(); y.m()\n}\n"
	}
	e := indexed(t, files)
	helper := compactText(t, e, core.QueryRequest{Action: "callers", Query: "h.ts::helper", Limit: 200})
	method := compactText(t, e, core.QueryRequest{Action: "callers", Query: "b.ts::B.m", Limit: 200})
	for i, form := range forms {
		file := fmt.Sprintf("u%d.ts", i)
		if !certainFrom(helper, file) || certainFrom(method, file) {
			t.Errorf("leak of %q", form)
		}
	}
	if t.Failed() {
		t.Log(helper + "\n" + method)
	}
}
