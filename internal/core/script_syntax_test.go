package core_test

import (
	"context"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/core"
	"time"

	"github.com/FreePeak/LeanKG/internal/jsts"
)

// syntaxCase is a small project and the sites that use symbol.
type syntaxCase struct {
	name, symbol string
	sites        []string // "<file>:<line>" of each use, and of nothing else
	files        map[string]string
}

// checkUses indexes each project, asks for the callers and compares: every site
// is an edge or a possible one, nothing else is, and the answer is complete.
func checkUses(t *testing.T, cases []syntaxCase) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			seen, unverified, note := usesOf(t, c.files, c.symbol)
			want := slices.Sorted(slices.Values(c.sites))
			if !slices.Equal(seen, want) || unverified {
				t.Errorf("%s: sites %v unverified %v (%s), want %v complete", c.symbol, seen, unverified, note, want)
			}
		})
	}
}

func usesOf(t *testing.T, files map[string]string, symbol string) (sites []string, unverified bool, note string) {
	t.Helper()
	got, err := engineOver(t, files).Relations(context.Background(), "callers", symbol, 0, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range append([]core.Relations{got}, got.Groups...) {
		for _, r := range a.Rows {
			for _, line := range r.Lines {
				sites = append(sites, fmt.Sprintf("%s:%d", r.File, line))
			}
		}
		for _, s := range a.Possible {
			site, _, _ := strings.Cut(s, " | ")
			sites = append(sites, site)
		}
		unverified = unverified || a.Unverified
		note += a.Note
	}
	slices.Sort(sites)
	return slices.Compact(sites), unverified, note
}

// A word that is not reserved is a name like any other: only its use as syntax
// is no use of it.
func TestScriptFunctionNamedLikeAKeyword(t *testing.T) {
	lib := "export function get(k) {}\nexport function from(v) {}\nexport function is(n) {}\nexport function type(v) {}\nexport function async(f) {}\nexport function of(v) {}\n"
	use := "import { get, from, is, type, async, of } from './lib'\n" +
		"export function run(xs) {\n  get('x')\n  from('y')\n  is(1)\n  xs.map(type)\n  return as(1)\n}\n" +
		"export const later = async (a) => a\nexport async function wait() {}\ntype A = string\n" +
		"export function each(xs) { for (const x of (xs)) x }\n"
	files := map[string]string{"lib.ts": lib, "app.ts": use}
	checkUses(t, []syntaxCase{
		{"get", "lib.ts::get", []string{"app.ts:3"}, files},
		{"from", "lib.ts::from", []string{"app.ts:4"}, files},
		{"is", "lib.ts::is", []string{"app.ts:5"}, files},
		{"passed on", "lib.ts::type", []string{"app.ts:6"}, files},
		{"async is syntax", "lib.ts::async", nil, files},
		{"of is syntax", "lib.ts::of", nil, files},
		{"same file, after a type", "a.ts::is", []string{"a.ts:3"}, map[string]string{
			"a.ts": "function is(n: number) {}\nconst s: string = ''\nis(1)\n",
		}},
		{"default import named from", "lib.ts::make", []string{"app.ts:2"}, map[string]string{
			"lib.ts": "export default function make() {}\n", "app.ts": "import from from './lib'\nfrom()\n",
		}},
	})
}

// The code in the body of a namespace or an enum runs: it is read, and what a
// namespace exports is not what the file exports.
func TestScriptNamespaceAndEnumBodies(t *testing.T) {
	lib := "export function brew() {}\n"
	ns := "import { brew } from './lib'\nexport namespace Tea {\n  export function go() { brew() }\n  export const cup = () => brew()\n}\nenum Kind { Hot = brew(), Cold = Hot + 1 }\nexport const enum Size { Small = brew() }\n"
	two := "export function go() {}\nexport namespace N {\n  export function go() {}\n  export class K {}\n  export const c = () => 1\n}\n"
	checkUses(t, []syntaxCase{
		{"calls in the bodies", "lib.ts::brew", []string{"ns.ts:3", "ns.ts:4", "ns.ts:6", "ns.ts:7"}, map[string]string{"lib.ts": lib, "ns.ts": ns}},
		{"a member of an enum is no use", "lib.ts::brew", nil, map[string]string{"lib.ts": lib, "e.ts": "enum E { brew = 1, b = brew << 1 }\n"}},
		{"a namespace member from another file", "ns.ts::go", []string{"use.ts:2"}, map[string]string{
			"lib.ts": lib, "ns.ts": ns, "use.ts": "import { Tea } from './ns'\nexport function use() { Tea.go() }\n",
		}},
		{"the file's own export", "two.ts::go", []string{"use.ts:2"}, map[string]string{
			"two.ts": two, "use.ts": "import { go } from './two'\nexport function use() { go() }\n",
		}},
		{"declared only", "lib.ts::brew", nil, map[string]string{"lib.ts": lib, "d.ts": "declare namespace D { function brew(): void }\ndeclare enum F { a }\n"}},
	})
}

// A "/" is a division or the start of a regular expression by what is before
// it; taking one for the other swallows the code that follows.
func TestScriptSlashAfterAParenOrABang(t *testing.T) {
	pot := "export function brew() {}\n"
	head := "import { brew } from './pot'\n"
	cases := map[string]string{
		"regex after if":            "export function f(x, s) {\n  if (x) /`/.test(s)\n  brew()\n}\n",
		"regex after while":         "export function f(x, s) {\n  while (x) /'/.test(s), x--\n  brew()\n}\n",
		"regex after a prefix bang": "export function f(x, s) {\n  if (x) !/`/.test(s)\n  brew()\n}\n",
		"division after non-null":   "export function f(x) {\n\n  return x! / brew() / 2\n}\n",
		"division after increment":  "export function f(i) {\n\n  return i++ / brew() / 2\n}\n",
		"division after a paren":    "export function f(i) {\n\n  return (i) / brew() / 2\n}\n",
		"division after a property": "export function f(i) {\n\n  return i.return / brew() / 2\n}\n",
		"namespace is a value here": "export function f(namespace) {\n  if (namespace) return namespace\n  brew()\n}\n",
	}
	var all []syntaxCase
	for name, src := range cases {
		all = append(all, syntaxCase{name, "pot.ts::brew", []string{"a.ts:4"}, map[string]string{"pot.ts": pot, "a.ts": head + src}})
	}
	checkUses(t, all)
}

// "extends ns.Base" extends Base of ns, never ns.
func TestScriptDottedBaseClass(t *testing.T) {
	base := "export class Base { foo() {} }\nexport function foo() {}\n"
	app := "import * as ns from './base'\nexport class A extends ns.Base {\n  go() { this.foo() }\n}\n"
	files := map[string]string{"base.ts": base, "app.ts": app}
	checkUses(t, []syntaxCase{
		{"the method of the base", "base.ts::Base.foo", []string{"app.ts:3"}, files},
		{"not the function beside it", "base.ts::foo", nil, files},
		{"through a value", "base.ts::Base.foo", []string{"app.ts:3"}, map[string]string{
			"base.ts": base, "app.ts": "import { lib } from './lib'\nexport class A extends lib.Base {\n  go() { this.foo() }\n}\n",
			"lib.ts": "import { Base } from './base'\nexport const lib = { Base }\n",
		}},
	})
}

// A name inside a type argument list is a type, not a use.
func TestScriptTypeArgumentsAreNoUse(t *testing.T) {
	lib := "export function save() {}\n"
	app := "import { useState } from 'react'\nimport { save } from './lib'\nexport function f(o) {\n" +
		"  useState<{ save: () => void }>(null)\n  new Map<string, { save(): void }>()\n  o.on<{ save: 1 }>('x')\n  return o\n}\n" +
		"export const id = <T extends { save(): void }>(x: T) => x\n" +
		"export function g(a, b) { return a < save() && b > (a) }\n" +
		"export function h(a, b) { return a < 0 ? save() : b > (a) }\n"
	checkUses(t, []syntaxCase{
		{"type arguments", "lib.ts::save", []string{"app.ts:10", "app.ts:11"}, map[string]string{"lib.ts": lib, "app.ts": app, "package.json": `{"dependencies": {"react": "1"}}`}},
	})
}

// Input that stops in the middle of a clause loses only what it cut off.
func TestScriptCutOffClausesAreRead(t *testing.T) {
	head := "import { brew } from './pot'\nbrew()\n"
	for name, tail := range map[string]string{"import as": "import ${\nb\nas ", "export as": "export { a as", "exports": "module.exports =", "export star": "export * as"} {
		t.Run(name, func(t *testing.T) {
			sites, _, note := usesOf(t, map[string]string{"pot.ts": "export function brew() {}\n", "bad.js": head + tail}, "pot.ts::brew")
			if !slices.Equal(sites, []string{"bad.js:2"}) {
				t.Errorf("sites %v (%s), want the call above the cut", sites, note)
			}
		})
	}
}

// The variable of a loop lives in the loop.
func TestScriptLoopVariableScope(t *testing.T) {
	lib := "export function item() {}\n"
	head := "import { item } from './lib'\n"
	checkUses(t, []syntaxCase{
		{"after the loop", "lib.ts::item", []string{"a.ts:4"}, map[string]string{"lib.ts": lib,
			"a.ts": head + "export function f(xs) {\n  for (const item of xs) { item() }\n  item()\n}\n"}},
		{"unbraced", "lib.ts::item", []string{"a.ts:4"}, map[string]string{"lib.ts": lib,
			"a.ts": head + "export function f(xs) {\n  for (let item = 0; item < 3; item++) xs(item)\n  item()\n}\n"}},
		{"destructured, for await", "lib.ts::item", []string{"a.ts:4"}, map[string]string{"lib.ts": lib,
			"a.ts": head + "export async function f(xs) {\n  for await (const [item] of xs) { item() }\n  item()\n}\n"}},
	})
}

// The default export of a call that wraps a name is that name; of any other
// call it is not the function called.
func TestScriptDefaultExportOfACall(t *testing.T) {
	panel := func(export string) string {
		return "import { observer } from 'mobx'\nexport function Panel() { return null }\nexport default " + export + "\n"
	}
	app := "import View from './panel'\nexport function App() {\n  return <View />\n}\n"
	pkg := `{"dependencies": {"mobx": "1"}}`
	var cases []syntaxCase
	for _, export := range []string{"observer(Panel)", "React.memo(Panel)", "debounce(Panel, 10)", "Panel as any", "Panel;"} {
		cases = append(cases, syntaxCase{export, "panel.tsx::Panel", []string{"app.tsx:3"}, map[string]string{"panel.tsx": panel(export), "app.tsx": app, "package.json": pkg}})
	}
	store := "export function make(r) { return r }\nexport function reducer() {}\nexport default make(1)\n"
	cases = append(cases,
		syntaxCase{"a factory is not its product", "store.ts::make", []string{"store.ts:3"}, map[string]string{
			"store.ts": store, "app.ts": "import s from './store'\nexport function f() { s() }\n",
		}},
		syntaxCase{"wrapped by a declaration", "panel.tsx::Panel", []string{"app.tsx:3", "panel.tsx:4"}, map[string]string{
			"panel.tsx": panel("View") + "const View = observer(Panel)\n", "app.tsx": app, "package.json": pkg,
		}},
	)
	checkUses(t, cases)

	// What an unknown wrapper returns may run the name: the answer says so.
	for _, export := range []string{"connect(1)(Panel)", "withRouter(Panel)"} {
		t.Run(export, func(t *testing.T) {
			_, unverified, note := usesOf(t, map[string]string{"panel.tsx": panel(export), "app.tsx": app}, "panel.tsx::Panel")
			if !unverified || !strings.Contains(note, "panel.tsx") {
				t.Errorf("unverified %v note %q, want panel.tsx named", unverified, note)
			}
		})
	}
}

// Forms of a call that a comparison with the TypeScript compiler found missing.
func TestScriptFormsOfACall(t *testing.T) {
	lib := "export function sql() {}\nexport function save() {}\n"
	app := "import { sql, save } from './lib'\nimport * as lib from './lib'\nexport function f(db: any, x) {\n" +
		"  sql`SELECT ${x}`\n  db.sql<string>`SELECT`\n  ;(save as (n: number) => void)(1)\n  ;(lib.save satisfies unknown)(2)\n  ;(lib.save)!(3)\n" +
		"  type Id = `a-${string}-${typeof save}`\n  return x\n}\n"
	files := map[string]string{"lib.ts": lib, "app.ts": app}
	checkUses(t, []syntaxCase{
		{"tagged template", "lib.ts::sql", []string{"app.ts:4", "app.ts:5"}, files},
		// "typeof save" in a type uses save too.
		{"a cast or a paren before the arguments", "lib.ts::save", []string{"app.ts:6", "app.ts:7", "app.ts:8", "app.ts:9"}, files},
	})
	// "new ns.Thing()" creates Thing: it names ns and does not call it.
	got, err := engineOver(t, map[string]string{
		"lib.ts": "export class Errors { static Missing = class {} }\n",
		"a.ts":   "import type { Errors } from './lib'\nexport function f() { return new Errors.Missing() }\n",
	}).Relations(context.Background(), "callers", "lib.ts::Errors", 0, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range got.Rows {
		if r.Rel == "calls" {
			t.Errorf("new of a member listed as a call: %v", r)
		}
	}
}

// Code that follows another construct is read as itself, not as part of it.
func TestScriptCodeAfterAConstruct(t *testing.T) {
	lib := "export function brew() {}\n"
	head := "import { brew } from './lib'\n"
	for name, c := range map[string]struct {
		src   string
		sites []string
	}{
		"as const, then a call":     {"export const a = [1] as const\nbrew()\n", []string{"a.ts:3"}},
		"as const, then a function": {"const a = {} as const\nexport function f() {\n  brew()\n}\n", []string{"a.ts:4"}},
		"a call after break":        {"export function f(x) {\n  for (;;) {\n    break\n    brew()\n  }\n}\n", []string{"a.ts:5"}},
		"a block after a case":      {"export function f(x) {\n  switch (x.a) {\n    case x.b: {\n      if (brew()) return\n      brew()\n    }\n    default: {\n      brew()\n    }\n  }\n}\n", []string{"a.ts:5", "a.ts:6", "a.ts:9"}},
		"an overload with a type":   {"class C {\n  select(): Builder<undefined>\n  select<T>(a?: T): Builder<T> {\n    return brew()\n  }\n  other() { brew() }\n}\n", []string{"a.ts:5", "a.ts:7"}},
		"an object after a colon":   {"export const o = { a: { b() { brew() }, 'c': 1, ...d } }\n", []string{"a.ts:2"}},
	} {
		t.Run(name, func(t *testing.T) {
			sites, unverified, note := usesOf(t, map[string]string{"lib.ts": lib, "a.ts": head + c.src}, "lib.ts::brew")
			if !slices.Equal(sites, c.sites) || unverified {
				t.Errorf("sites %v unverified %v (%s), want %v complete", sites, unverified, note, c.sites)
			}
		})
	}
	// A method of a class is defined also after an overload, and of an object
	// that follows a ":".
	checkUses(t, []syntaxCase{
		{"a method after an overload", "c.ts::C.other", []string{"c.ts:4"}, map[string]string{
			"c.ts": "export class C {\n  select(): Builder<undefined>\n  other() {}\n  go() { this.other() }\n}\n",
		}},
	})
}

// A property name under which a function is stored is another name of it.
func TestScriptFunctionStoredUnderAProperty(t *testing.T) {
	users := "export function getUser() {}\n"
	save := "export function save() {}\n"
	routes := func(imp, use string) string {
		return imp + "\nexport function routes(app: any) {\n  app.get('/', " + use + ")\n}\n"
	}
	checkListed(t, []openCase{
		{"default object", "users.ts::getUser", []string{"app.ts:3"}, map[string]string{
			"users.ts": users + "export default { getUser }\n", "app.ts": routes("import users from './users'", "users.getUser"),
		}},
		{"module.exports", "users.js::getUser", []string{"app.js:3"}, map[string]string{
			"users.js": "function getUser() {}\nmodule.exports = { getUser }\n",
			"app.js":   "const users = require('./users')\nexports.routes = (app) => {\n  app.get('/', users.getUser)\n}\n",
		}},
		{"shorthand in a named object", "a.ts::save", []string{"b.tsx:3"}, map[string]string{
			"a.ts":  save + "export const actions = { save }\n",
			"b.tsx": "import { actions } from './a'\nexport function B() {\n  return <button onClick={actions.save} />\n}\n",
		}},
		{"under another name", "a.ts::getUser", []string{"b.tsx:3", "b.tsx:4"}, map[string]string{
			"a.ts":  "export function getUser() {}\nexport const actions = { user: getUser }\n",
			"b.tsx": "import { actions } from './a'\nexport function B(x: any) {\n  x.on(actions.user)\n  actions.user()\n  return null\n}\n",
		}},
		{"returned by a hook", "h.ts::save", []string{"b.tsx:4"}, map[string]string{
			"h.ts":  "export function useSave() {\n  function save() {}\n  return { save }\n}\n",
			"b.tsx": "import { useSave } from './h'\nexport function B() {\n  const s = useSave()\n  return <button onClick={s.save} />\n}\n",
		}},
		{"required member", "a.js::save", []string{"c.js:3"}, map[string]string{
			"a.js": "function save() {}\nexports.save = save\n",
			"b.js": "module.exports = { save: require('./a').save }\n",
			"c.js": "const api = require('./b')\nfunction f(x) {\n  x.on(api.save)\n}\n",
		}},
		{"assigned to a property", "card.tsx::CardHeader", []string{"app.tsx:3"}, map[string]string{
			"card.tsx": "export function Card() { return null }\nfunction CardHeader() { return null }\nCard.Header = CardHeader\n",
			"app.tsx":  "import { Card } from './card'\nexport function App() {\n  return <Card.Header />\n}\n",
		}},
		{"assigned, memo", "card.tsx::CardBody", []string{"app.tsx:3"}, map[string]string{
			"card.tsx": "import { memo } from 'react'\nexport function Card() { return null }\nfunction CardBody() { return null }\nCard.Body = memo(CardBody)\n",
			"app.tsx":  "import { Card } from './card'\nexport function App() {\n  return <Card.Body />\n}\n",
		}},
		{"stored twice over", "a.ts::getUser", []string{"c.ts:2"}, map[string]string{
			"a.ts": "export function getUser() {}\n",
			"b.ts": "import { getUser } from './a'\nexport const api = { user: getUser }\n",
			"c.ts": "import { api } from './b'\nconst o = { current: api.user }\nexport function f(x: any) { x.on(o.current) }\n",
		}},
	})
}

// "import('./x').then((m) => …)" binds m to the module, and lazy and dynamic
// load what that arrow picks.
func TestScriptThenOfADynamicImport(t *testing.T) {
	chart := "export function Chart() { return null }\nexport default function Other() { return null }\nexport function run() {}\n"
	pkg := `{"dependencies": {"next": "1", "react": "1"}}`
	app := func(load string) map[string]string {
		return map[string]string{"chart.tsx": chart, "package.json": pkg,
			"app.tsx": "import dynamic from 'next/dynamic'\nconst C = " + load + "\nexport function App() {\n  return <C />\n}\n"}
	}
	picked := app("dynamic(() => import('./chart').then((m) => m.Chart))")
	wrapped := app("lazy(() => import('./chart').then(m => ({ default: m.Chart })))")
	checkUses(t, []syntaxCase{
		{"picked", "chart.tsx::Chart", []string{"app.tsx:2", "app.tsx:4"}, picked},
		{"picked, not the default", "chart.tsx::Other", nil, picked},
		{"wrapped as default", "chart.tsx::Chart", []string{"app.tsx:2", "app.tsx:4"}, wrapped},
		{"wrapped, not the default", "chart.tsx::Other", nil, wrapped},
		{"a member of m", "chart.tsx::run", []string{"a.ts:2"}, map[string]string{
			"chart.tsx": chart, "a.ts": "export function f() {\n  return import('./chart').then((m) => m.run())\n}\n",
		}},
		{"a destructured m", "chart.tsx::run", []string{"a.ts:2"}, map[string]string{
			"chart.tsx": chart, "a.ts": "export function f() {\n  return import('./chart').then(({ run }) => run())\n}\n",
		}},
	})
}

// A template runs names too and is not indexed: an answer over a name it holds
// is not complete.
func TestScriptTemplatesAreNamed(t *testing.T) {
	a := "export class Form { save() {} }\n"
	for file, src := range map[string]string{
		"form.component.html": "<button (click)=\"save()\">Save</button>\n",
		"bind.component.html": "<p>{{ save }}</p>\n",
		"doc.mdx":             "import { Form } from './a'\n\n<button onClick={new Form().save}>x</button>\n",
		"index.html":          "<script type=\"module\">\n  import { Form } from './a.js'\n  new Form().save()\n</script>\n",
		"inline.htm":          "<button onclick=\"form.save()\">x</button>\n",
	} {
		t.Run(file, func(t *testing.T) {
			_, unverified, note := usesOf(t, map[string]string{"a.ts": a, file: src}, "a.ts::Form.save")
			if !unverified || !strings.Contains(note, file) {
				t.Errorf("unverified %v note %q, want %s named", unverified, note, file)
			}
		})
	}
	checkUses(t, []syntaxCase{
		{"a page of prose", "a.ts::Form.save", nil, map[string]string{"a.ts": a, "about.html": "<p>We save your work.</p>\n"}},
		{"a template without the name", "a.ts::Form.save", nil, map[string]string{"a.ts": a, "x.component.html": "<p (click)=\"go()\">x</p>\n"}},
	})
}

// JavaScript has no type arguments: "<" and ">" there compare.
func TestScriptPlainScriptHasNoTypeArguments(t *testing.T) {
	lib := "export function limit() {}\n"
	checkUses(t, []syntaxCase{
		{"js", "lib.ts::limit", []string{"a.js:3"}, map[string]string{
			"lib.ts": lib, "a.js": "import { limit } from './lib'\nexport function f(i, j, k) {\n  check(i < limit, j > (k))\n}\n",
		}},
		{"jsx", "lib.ts::limit", []string{"a.jsx:3"}, map[string]string{
			"lib.ts": lib, "a.jsx": "import { limit } from './lib'\nexport function f(i, j, k) {\n  check(i < limit, j > (k))\n}\n",
		}},
		{"tsx keeps them", "lib.ts::limit", nil, map[string]string{
			"lib.ts": lib, "a.tsx": "import { limit } from './lib'\nexport function f(i) {\n  check<limit, number>(i)\n}\n",
		}},
	})
}

// A file far past what real code holds is given up, and said so, instead of
// costing seconds and hundreds of megabytes.
func TestScriptHugeShapesAreBounded(t *testing.T) {
	var object strings.Builder
	object.WriteString("const o = {\n")
	for i := range 30_000 {
		fmt.Fprintf(&object, "m%d() { o.m%d(); brew() },\n", i, (i+1)%30_000)
	}
	cases := map[string]string{
		"nested objects": strings.Repeat("const o={a(){", 30_000) + "brew()",
		"one object":     object.String() + "}\nbrew()\n",
		"nested classes": strings.Repeat("class A{m(){this.q();", 20_000) + "brew()",
		"statements":     strings.Repeat("a;", 500_000) + "brew()",
		"a long chain":   "a" + strings.Repeat(".b", 500_000) + ";brew()",
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			start := time.Now()
			f := jsts.Parse([]byte(src), true, false)
			d := time.Since(start)
			runtime.ReadMemStats(&after)
			if mb := (after.TotalAlloc - before.TotalAlloc) >> 20; !f.Incomplete || mb > 300 || d > time.Second {
				t.Errorf("incomplete %v, %d MB, %v", f.Incomplete, mb, d)
			}
			start = time.Now()
			_, unverified, note := usesOf(t, map[string]string{"pot.ts": "export function brew() {}\n", "bad.js": "import { brew } from './pot'\n" + src}, "pot.ts::brew")
			if d := time.Since(start); !unverified || !strings.Contains(note, "bad.js") || d > 5*time.Second {
				t.Errorf("unverified %v note %q after %v", unverified, note, d)
			}
		})
	}
}
