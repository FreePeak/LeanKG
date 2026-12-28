package core_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/core"
)

const scriptNames = "export namespace NS { export interface Inner {} }\n" +
	"export function mf() {}\nexport namespace mf { export interface Opt {} }\n" +
	"export interface T1 {}\nexport interface Item {}\nexport enum F { Q }\n" +
	"export interface Event {}\nexport interface Element {}\nexport interface Ctx {}\nexport interface Shape {}\n"

// Every place a type can be written is a use of it, and a name that only looks
// like it is none: the answer says complete, so both have to be right.
func TestScriptTypeAnswers(t *testing.T) {
	e := indexed(t, map[string]string{
		"m.ts": scriptNames,
		"ns.ts": "import { NS, mf } from './m'\nexport function a(x: NS.Inner) {}\n" +
			"export class C implements NS.Inner {}\nexport function b(x: mf.Opt) {}\n" +
			"export function d(x: import('./m').NS.Inner) {}\n",
		"pos.ts": "import { T1 } from './m'\n" +
			"export const h = (v) => { const a = <T1>v; return a }\n" +
			"export const i = (g) => { const b = <T1>g(); return b }\n" +
			"export const j = (g) => { const c = g<T1>\n return c }\n" +
			"export function k(g) { const d = <T1>(g())\n const e: T1 = d; return e }\n",
		"jsx.tsx": "import { T1 } from './m'\nimport { Foo } from './foo'\nexport function l() { return <Foo<T1> /> }\n",
		"foo.tsx": "export function Foo() { return null }\n",
		"infer.ts": "import { Item } from './m'\n" +
			"export type U<A> = A extends { v: infer Item } ? Item : never\n" +
			"export type V<A> = A extends [infer Item extends object] ? Item[] : never\n" +
			"export function keep(x: Item) {}\n",
		"arrow.ts": "import { T1 } from './m'\nexport const p = async <T1,>(x: T1) => x\n" +
			"export const q = async <T1>(x: T1) => x\n",
		"lib6.ts": "export * as b from './lib6b'\n", "lib6b.ts": "export * as c from './lib6c'\n",
		"lib6c.ts": "export interface Deep {}\n",
		"deep.ts":  "import * as a from './lib6'\nexport function r(x: a.b.c.Deep) {}\n",
		"all.ts": "import * as all from './m'\nexport function s(x: all.F.Q) {}\n" +
			"export function u(v: typeof import('./fn').helper) {}\n",
		"fn.ts": "export function helper() {}\n",
		"amb.ts": "import { Ctx } from './m'\ndeclare namespace N {\n class K<Ctx> extends Object { m(x: Ctx): void }\n" +
			" function f<Ctx>(x: Ctx): Ctx\n type Z<Ctx> = Ctx[]\n}\n",
		"platform.ts":   "export function v(e: Event): JSX.Element { return null }\n",
		"global.ts":     "interface Everywhere {}\n",
		"usesglobal.ts": "export function w(e: Everywhere) {}\n",
		"box.ts": "import { Shape } from './m'\nexport class Box implements Shape {}\n" +
			"export class Pin implements Shape { p: number }\n",
	})
	for _, c := range []struct {
		symbol    string
		want, not []string
		state     string
	}{
		{"m.ts::Inner", []string{"ns.ts:2 possible", ":3 possible", ":5 possible"}, nil, "possible=3"},
		{"m.ts::Opt", []string{"ns.ts:4 possible"}, nil, "possible=1"},
		{"m.ts::T1", []string{"pos.ts:2 h references", "pos.ts:3 i references", "pos.ts:4 j references", "pos.ts:6,7 k references", "jsx.tsx:3 l references"}, []string{"arrow.ts"}, "complete"},
		{"m.ts::Item", []string{"infer.ts:4 keep references"}, []string{"infer.ts:2", "infer.ts:3"}, "complete"},
		{"lib6c.ts::Deep", []string{"deep.ts:2 r references"}, nil, "complete"},
		{"m.ts::F", []string{"all.ts:2 s references"}, nil, "complete"},
		{"fn.ts::helper", []string{"all.ts:3 u references"}, nil, "complete"},
		{"m.ts::Ctx", nil, []string{"amb.ts"}, "complete"},
		{"m.ts::Event", nil, []string{"platform.ts"}, "complete"},
		{"m.ts::Element", nil, []string{"platform.ts"}, "complete"},
		{"global.ts::Everywhere", []string{"usesglobal.ts:1 possible"}, nil, "possible=1"},
		{"m.ts::Shape", []string{"box.ts:2 Box implements", "box.ts:3 Pin implements", ": 2, complete"}, []string{"references"}, "complete"},
	} {
		text := compactText(t, e, core.QueryRequest{Action: "callers", Query: c.symbol})
		last := text[strings.LastIndex(strings.TrimRight(text, "\n"), "\n")+1:]
		for _, want := range c.want {
			if !strings.Contains(text, want) {
				t.Errorf("%s: no %q in\n%s", c.symbol, want, text)
			}
		}
		for _, not := range c.not {
			if strings.Contains(text, not) {
				t.Errorf("%s: %q in\n%s", c.symbol, not, text)
			}
		}
		if !strings.Contains(last, c.state) || strings.Contains(last, "not verified") {
			t.Errorf("%s: state is not %q:\n%s", c.symbol, c.state, text)
		}
	}
}

// Past the limit of types and constants a file keeps its functions, and an
// answer that the rest can change says so.
func TestScriptSymbolLimit(t *testing.T) {
	var big strings.Builder
	big.WriteString("import { run, Kept } from './lib'\nexport function use(k: Kept) { return run() }\n")
	for i := range 5001 {
		fmt.Fprintf(&big, "export type T%d = string\n", i)
	}
	big.WriteString("export const late = build(run)\nexport function after() { return run() }\n")
	e := indexed(t, map[string]string{
		"lib.ts": "export function run() {}\nexport interface Kept {}\n",
		"big.ts": big.String(),
	})
	text := compactText(t, e, core.QueryRequest{Action: "callers", Query: "lib.ts::run"})
	for _, want := range []string{"use calls", "after calls", "complete"} {
		if !strings.Contains(text, want) || strings.Contains(text, "not verified") {
			t.Errorf("callers of a function: no %q in\n%s", want, text)
		}
	}
	for action, symbol := range map[string]string{"callers": "lib.ts::Kept", "impact": "lib.ts::run"} {
		if text := compactText(t, e, core.QueryRequest{Action: action, Query: symbol}); !strings.Contains(text, "not every type and constant is indexed in big.ts") || !strings.Contains(text, "not verified") {
			t.Errorf("%s %s does not say what is left out:\n%s", action, symbol, text)
		}
	}
}

// Impact climbs from a method to its class, and not from there to everyone who
// names the class as a type. From a type it follows those names.
func TestScriptImpactStopsAtTypeNames(t *testing.T) {
	e := indexed(t, map[string]string{
		"svc.ts": "export class Svc {\n  run() { return 1 }\n}\nexport interface Top {}\nexport function solve() { return 1 }\n",
		"a.ts": "import { Svc, Top, solve } from './svc'\n" +
			"export function held(s: Svc) {}\n" +
			"export function make() { return new Svc().run() }\n" +
			"export interface Mid extends Top {}\n" +
			"export function deep(m: Mid) {}\n" +
			"export function shaped(x: typeof solve) {}\n" +
			"export const table = build(solve)\n" +
			"export function reader() { return table.get() }\n" +
			"export type Row = typeof table\n",
	})
	impact := func(symbol string) string {
		return compactText(t, e, core.QueryRequest{Action: "impact", Query: symbol, Args: map[string]any{"depth": 3}})
	}
	for symbol, c := range map[string]struct{ want, not []string }{
		"svc.ts::Svc.run": {[]string{"make", "Svc"}, []string{"held"}},
		"svc.ts::Svc":     {[]string{"make", "held"}, nil},
		"svc.ts::Top":     {[]string{"Mid", "deep"}, nil},
		"svc.ts::solve":   {[]string{"table", "reader"}, []string{"shaped", "Row"}},
		"a.ts::table":     {[]string{"reader", "Row"}, nil},
	} {
		text := impact(symbol)
		rows := text[:strings.LastIndex(strings.TrimRight(text, "\n"), "\n")+1]
		for _, want := range c.want {
			if !strings.Contains(rows, want) {
				t.Errorf("impact of %s: no %q in\n%s", symbol, want, text)
			}
		}
		for _, not := range c.not {
			if strings.Contains(rows, not) {
				t.Errorf("impact of %s: %q in\n%s", symbol, not, text)
			}
		}
	}
}

// Types and built constants do not push what runs out of the first rows; asked
// for by name they keep their place.
func TestScriptSearchKeepsCodeFirst(t *testing.T) {
	var types strings.Builder
	for i := range 40 {
		fmt.Fprintf(&types, "export interface Order%d { order: string }\n", i)
	}
	types.WriteString("export const orderSchema = build('order')\nexport interface Invoice {}\n")
	e := indexed(t, map[string]string{
		"types.ts": types.String(),
		"code.ts": "export function loadOrder(order) { return order }\nexport function saveOrder(order) { return order }\n" +
			"export function invoice(order) { return order }\n",
	})
	hits := func(q string) []map[string]any {
		out, err := e.Query(t.Context(), core.QueryRequest{Query: q, Limit: 5})
		if err != nil {
			t.Fatal(err)
		}
		h, _ := out["hits"].([]map[string]any)
		return h
	}
	got := hits("order")
	var names []string
	for _, h := range got {
		names = append(names, h["name"].(string))
	}
	if first := strings.Join(names[:min(3, len(names))], " "); !strings.Contains(first, "loadOrder") || !strings.Contains(first, "saveOrder") || !strings.Contains(first, "invoice") {
		t.Errorf("search order: %v", names)
	}
	for _, q := range []string{"Invoice", "Order7"} {
		if got := hits(q); len(got) == 0 || got[0]["name"] != q {
			t.Errorf("search %s: %v", q, got)
		}
	}
}

// A mention is followed through any number of types, fields and typeof, and no
// further once the walk has climbed to a class or passed a function.
func TestScriptImpactFollowsMentionChains(t *testing.T) {
	e := indexed(t, map[string]string{
		"t.ts": "export interface Deep { n: number }\nexport interface Color { c: string }\nexport class Cls {}\n" +
			"export class Svc { run() { return 1 } }\n",
		"a.ts": "import { Deep, Color, Cls, Svc } from './t'\n" +
			"type Mid = Deep[]\ntype Top = Mid | null\nexport function useTop(t: Top) {}\n" +
			"export interface Props { color: Color }\nexport interface Outer { props: Props }\nexport function paint(o: Outer) {}\n" +
			"type One = Cls[]\ntype Two = One | null\nexport function useTwo(t: Two) {}\n" +
			"export const cfg = build()\ntype Cfg = typeof cfg\nexport function readCfg(c: Cfg) {}\n" +
			"export function run() { return new Svc().run() }\nexport function held(s: Svc) {}\n" +
			"export function givesDeep(d: Deep) {}\nexport type Back = typeof givesDeep\n",
	})
	for symbol, c := range map[string]struct{ want, not []string }{
		"t.ts::Deep":    {[]string{"useTop", "givesDeep"}, []string{"Back"}},
		"t.ts::Color":   {[]string{"paint"}, nil},
		"t.ts::Cls":     {[]string{"useTwo"}, nil},
		"a.ts::cfg":     {[]string{"readCfg"}, nil},
		"t.ts::Svc.run": {[]string{"run"}, []string{"held"}},
	} {
		text := compactText(t, e, core.QueryRequest{Action: "impact", Query: symbol, Args: map[string]any{"depth": 3}})
		rows := text[:strings.LastIndex(strings.TrimRight(text, "\n"), "\n")+1]
		for _, want := range c.want {
			if !strings.Contains(rows, want) {
				t.Errorf("impact of %s: no %q in\n%s", symbol, want, text)
			}
		}
		for _, not := range c.not {
			if strings.Contains(rows, not) {
				t.Errorf("impact of %s: %q in\n%s", symbol, not, text)
			}
		}
	}
}

// An import alias of a namespace member is a use of the member's name.
func TestScriptImportAliasIsOpen(t *testing.T) {
	e := indexed(t, map[string]string{
		"box.ts": "export namespace Box {\n  export interface Item { v: number }\n  export function helper() {}\n}\n",
		"a.ts":   "import { Box } from './box'\nimport It = Box.Item\nexport function take(i: It) { return i.v }\n",
		"b.ts":   "import { Box } from './box'\nimport help = Box.helper\nexport function go() { help() }\n",
	})
	for _, c := range [][2]string{{"callers", "box.ts::Item"}, {"impact", "box.ts::Item"}, {"callers", "box.ts::helper"}, {"impact", "box.ts::helper"}} {
		text := compactText(t, e, core.QueryRequest{Action: c[0], Query: c[1]})
		if strings.Contains(text, ": 0, complete") {
			t.Errorf("%s %s misses the alias:\n%s", c[0], c[1], text)
		}
	}
}

// What "declare global" of a module file declares is used without an import.
func TestScriptDeclareGlobal(t *testing.T) {
	e := indexed(t, map[string]string{
		"g.ts": "export {}\ndeclare global {\n  class GK {}\n  interface GI {}\n  enum GE { A }\n}\n",
		"a.ts": "export function k(x: GK) {}\nexport function i(x: GI) {}\nexport function n(x: GE) {}\n",
	})
	for _, name := range []string{"GK", "GI", "GE"} {
		for _, action := range []string{"callers", "impact"} {
			text := compactText(t, e, core.QueryRequest{Action: action, Query: "g.ts::" + name})
			if strings.Contains(text, ": 0, complete") {
				t.Errorf("%s %s misses the global:\n%s", action, name, text)
			}
		}
	}
}

// An alias is one of B only when it is B or an intersection with B.
func TestScriptAliasHeritage(t *testing.T) {
	e := indexed(t, map[string]string{
		"a.ts": "export interface Row { id: string }\nexport interface Box<T> { v: T }\n" +
			"export type Rows = Row[]\nexport type Ids = Row[\"id\"]\n" +
			"export type Same = Row\nexport type Both = Row & { x: 1 }\nexport type Gen = Box<string>\n" +
			"export interface Sub extends Row {}\nexport type Cut = Row[] & { x: 1 }\n",
	})
	// An impact row names the relation it was reached through.
	text := compactText(t, e, core.QueryRequest{Action: "impact", Query: "a.ts::Row", Args: map[string]any{"depth": 1}})
	for _, want := range []string{"Rows references", "Ids references", "Cut references", "Same inherits_from", "Both inherits_from", "Sub inherits_from"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in\n%s", want, text)
		}
	}
	if text := compactText(t, e, core.QueryRequest{Action: "impact", Query: "a.ts::Box"}); !strings.Contains(text, "Gen inherits_from") {
		t.Errorf("generic alias:\n%s", text)
	}
}

// Type arguments of a value that is not called are read before what follows it.
func TestScriptTypeArgumentsBeforeAnOperator(t *testing.T) {
	src := "import { Dep } from './d'\n"
	forms := []string{
		"return g<Dep> satisfies unknown", "return g<Dep> as unknown", "return (g<Dep>)", "return h(g<Dep>, 1)",
		"const a = g<Dep>;", "return [g<Dep>]", "const b = g<Dep>\n  return b",
	}
	want := []string{}
	for i, form := range forms {
		src += fmt.Sprintf("export function f%d(g, h) {\n  %s\n}\n", i, form)
		want = append(want, fmt.Sprintf("f%d references", i))
	}
	e := indexed(t, map[string]string{"d.ts": "export interface Dep {}\n", "a.ts": src})
	text := compactText(t, e, core.QueryRequest{Action: "callers", Query: "d.ts::Dep"})
	for _, w := range want {
		if !strings.Contains(text, w) {
			t.Errorf("no %q in\n%s", w, text)
		}
	}
}

// What a file leaves out can hold the next step of callers with a depth.
func TestScriptSymbolLimitCallersDepth(t *testing.T) {
	var big strings.Builder
	big.WriteString("import { inner, wrap } from './lib'\n")
	for i := range 5001 {
		fmt.Fprintf(&big, "export type T%d = string\n", i)
	}
	big.WriteString("export const late = wrap(() => inner())\nexport function useLate() { return late() }\n")
	e := indexed(t, map[string]string{
		"lib.ts": "export function inner() {}\nexport function wrap(f) { return f }\n",
		"big.ts": big.String(),
	})
	text := compactText(t, e, core.QueryRequest{Action: "callers", Query: "lib.ts::inner", Args: map[string]any{"depth": 3}})
	if !strings.Contains(text, "useLate") && !strings.Contains(text, "not verified") {
		t.Errorf("callers with a depth is complete:\n%s", text)
	}
	out, err := e.Query(t.Context(), core.QueryRequest{Action: "callers", Query: "lib.ts::inner", Args: map[string]any{"depth": 3}})
	if err != nil {
		t.Fatal(err)
	}
	if note := fmt.Sprint(out["possible_note"], out["not_searched"], out["note"]); !strings.Contains(note, "not every type and constant") {
		t.Errorf("sites of callers with a depth do not say what is left out: %v", out)
	}
}
