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
		`with (o) { var x = o }`,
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
			if text := compactText(t, e, core.QueryRequest{Action: "callers", Query: "f.ts::x"}); strings.Contains(text, " b calls") || !strings.Contains(text, "possible=1") {
				t.Errorf("want possible only:\n%s", text)
			}
		})
	}
}

// A "var" in the body of a function or a namespace stays there.
func TestScriptVarStaysInItsFunction(t *testing.T) {
	for name, block := range map[string]string{
		"function":      "function g() { var x = o }",
		"next line":     "function g()\n  { var x = o }",
		"method line":   "class K { run()\n  { var x = o } }",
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

// certainFrom reports that the answer has a certain row of the file.
func certainFrom(text, file string) bool {
	return regexp.MustCompile(`(^|\n)` + regexp.QuoteMeta(file) + `:[\d,]+ \S+ calls`).MatchString(text)
}

// Seen from outside its block, a "var" takes certainty away and gives none: not
// for its own value, nor for the parameter, the catch binding or the variable of
// that name.
func TestScriptBlockVarSeenFromOutside(t *testing.T) {
	const set = "if (!x) { var x = new B() } x.m()"
	forms := []string{
		"function f(x) { SET }",
		"const f = x => { SET }",
		"const f = async x => { SET }",
		"class K { [\"go\"](x) { SET } }",
		"const o = { [k](x) { SET } }",
		"try {} catch (x) { var x = new B() } x.m()",
		"function f(x: B) { SET }",
		"function f() { if (c) { var x = new B() } x.m() }",
		"if (c) { var x = new B() } x.m()",
		"{ var x = new B() } x.m()",
		"var x = new B(); if (c) { var x = new B() } x.m()",
		"if (c) { var x = new B() } var x = new B(); x.m()",
		"function f() { if (a) { if (b) { var x = new B() } x.m() } }\nvar x = new B()",
		"function f() { if (c) { var {x} = o } x.m() }",
		"function f() { if (c) { var x = function () {} } x.m() }",
	}
	controls := []string{
		"function f(x) { var x = new B(); x.m() }",
		"function f(x) { if (!x) { var x = new B(); x.m() } }",
		"var x = new B(); if (c) { var x = new A() } function f() { var x = new B(); x.m() }",
		"function f(x: B) { x.m() }",
		"try {} catch (x) { var x = new B(); x.m() }",
		"function g() { if (c) { var x = new A() } }\nfunction f() { var x = new B(); x.m() }",
	}
	files := map[string]string{"m.ts": tsTwoShapes}
	for i, code := range forms {
		files[fmt.Sprintf("u%d.ts", i)] = "import { A, B } from './m'\n" + strings.ReplaceAll(code, "SET", set) + "\n"
	}
	for i, code := range controls {
		files[fmt.Sprintf("c%d.ts", i)] = "import { A, B } from './m'\n" + code + "\n"
	}
	e := indexed(t, files)
	for _, method := range []string{"A.m", "B.m"} {
		text := compactText(t, e, core.QueryRequest{Action: "callers", Query: "m.ts::" + method, Limit: 200})
		for i, code := range forms {
			file := fmt.Sprintf("u%d.ts", i)
			if certainFrom(text, file) || !strings.Contains(text, file) {
				t.Errorf("%s of %q: want possible", method, code)
			}
		}
		for i, code := range controls {
			if certainFrom(text, fmt.Sprintf("c%d.ts", i)) != (method == "B.m") {
				t.Errorf("%s of control %q", method, code)
			}
		}
		if t.Failed() {
			t.Log(text)
		}
	}
}

// A hidden name stays possible for what it may be: an import under another name,
// and whoever imports it again.
func TestScriptBlockVarHidesOtherNames(t *testing.T) {
	for name, use := range map[string]string{
		"alias":     "import { x as h } from './f'\nexport function b(o: any) {\n  if (o) { var h = o }\n  h()\n}\n",
		"top level": "import { x } from './f'\nif (c) { var x = c }\nx()\n",
	} {
		t.Run(name, func(t *testing.T) {
			e := indexed(t, map[string]string{"f.ts": "export function x() {}\n", "use.ts": use})
			text := compactText(t, e, core.QueryRequest{Action: "callers", Query: "f.ts::x"})
			if certainFrom(text, "use.ts") || !strings.Contains(text, "possible=1") {
				t.Errorf("want possible only:\n%s", text)
			}
		})
	}
}

// What a hidden name is exported again, extended or handed to a wrapper as is
// anything, so no answer past it is complete on less.
func TestScriptBlockVarHidesPastItsFile(t *testing.T) {
	const hide = "import { x, Base } from './f'\nif (c) { var x = c; var Base = c }\n"
	for name, tc := range map[string]struct{ use, far, query, want string }{
		"exported again": {"export { x }", "import { x } from './use'\nexport function far() { x() }", "f.ts::x", "far.ts"},
		"extended":       {"export class K extends Base { m() {} }", "import { Base } from './f'\nexport function far(b: Base) { b.m() }", "use.ts::K.m", "far.ts"},
		"wrapped":        {"import { wrap } from 'lib'\nexport default wrap(x)\nexport function here() {}", "", "use.ts::here", ""},
	} {
		t.Run(name, func(t *testing.T) {
			e := indexed(t, map[string]string{
				"f.ts":   "export function x() {}\nexport class Base { m() {} }\n",
				"use.ts": hide + tc.use + "\n",
				"far.ts": tc.far + "\n",
			})
			text := compactText(t, e, core.QueryRequest{Action: "callers", Query: tc.query})
			if certainFrom(text, "far.ts") || !strings.Contains(text, tc.want) || strings.Contains(text, ", complete") {
				t.Errorf("complete on less:\n%s", text)
			}
		})
	}
}

// A "var" in a method of an object in a function gives no certain row to a use
// outside, and takes no use away.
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
		if !strings.Contains(helper, file) || certainFrom(method, file) {
			t.Errorf("leak of %q", form)
		}
	}
	if t.Failed() {
		t.Log(helper + "\n" + method)
	}
}
