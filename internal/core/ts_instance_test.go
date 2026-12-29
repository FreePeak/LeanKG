package core_test

import (
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/core"
)

const tsInstanceEngine = "export class Base { stop() {} }\nexport class Engine extends Base { run() {} }\n"

// A constant that "new C()" sets has the type C in every module that takes it.
func TestScriptCallersOnExportedInstance(t *testing.T) {
	e := indexed(t, map[string]string{
		"engine.ts": tsInstanceEngine,
		"app.ts": "import { Engine } from './engine'\nexport const engine = new Engine()\n" +
			"const other = new Engine()\nexport { other as spare }\n",
		"def.ts":    "import { Engine } from './engine'\nexport default new Engine()\n",
		"named.ts":  "import { Engine } from './engine'\nconst held = new Engine()\nexport default held\n",
		"barrel.ts": "export { engine as again } from './app'\nexport { default as first } from './def'\n",
		"star.ts":   "export * from './app'\n",
		"use.ts": "import { engine, spare } from './app'\nimport { engine as renamed } from './app'\n" +
			"import unnamed from './def'\nimport held from './named'\nimport { again, first } from './barrel'\n" +
			"import { engine as starred } from './star'\nimport * as ns from './app'\n" +
			"export function a() { engine.run() }\nexport function b() { spare.run() }\n" +
			"export function c() { renamed.run() }\nexport function d() { unnamed.run() }\n" +
			"export function e() { held.run() }\nexport function f() { again.run() }\n" +
			"export function g() { first.run() }\nexport function h() { starred.run() }\n" +
			"export function i() { ns.engine.run() }\nexport function j() { engine.stop() }\n",
	})
	run := compactText(t, e, core.QueryRequest{Action: "callers", Query: "engine.ts::Engine.run"})
	for _, want := range []string{":8 a calls", ":9 b calls", ":10 c calls", ":11 d calls", ":12 e calls", ":13 f calls", ":14 g calls", ":15 h calls", ":16 i calls"} {
		if !strings.Contains(run, want) {
			t.Errorf("no %q in\n%s", want, run)
		}
	}
	if !strings.Contains(run, "9, complete") {
		t.Errorf("want 9 complete callers:\n%s", run)
	}
	if stop := compactText(t, e, core.QueryRequest{Action: "callers", Query: "engine.ts::Base.stop"}); !strings.Contains(stop, ":17 j calls") {
		t.Errorf("inherited method:\n%s", stop)
	}
}

// What the compiler would not type as the class is no certain caller of it.
func TestScriptCallersOnUnsureInstance(t *testing.T) {
	for name, app := range map[string]string{
		"reassigned let":   "import { Engine } from './engine'\nimport { Other } from './other'\nexport let engine: any = new Engine()\nengine = new Other()\n",
		"let":              "import { Engine } from './engine'\nimport { Other } from './other'\nexport let engine = new Engine()\nexport function swap() { engine = new Other() as any }\n",
		"other annotation": "import { Engine, Base } from './engine'\nexport const engine: Base = new Engine()\n",
		"union":            "import { Engine } from './engine'\nimport { Other } from './other'\nexport const engine: Other | Engine = new Engine()\n",
		"array":            "import { Engine } from './engine'\nexport const engine: Engine[] = []\n",
		"cast":             "import { Engine } from './engine'\nexport const engine = new Engine() as any\n",
		"chained":          "import { Engine } from './engine'\nexport const engine = new Engine().wrap()\n",
		"fallback":         "import { Engine } from './engine'\nimport { Other } from './other'\nexport const engine = new Engine() && new Other()\n",
		"unknown class":    "export const engine = new Missing()\n",
		"union over lines": "import { Engine } from './engine'\nimport { Other } from './other'\nexport const engine: Engine\n  | Other = new Other()\n",
		"alias annotated":  "import { Engine } from './engine'\nimport { Runner } from './other'\nconst made = new Engine()\nexport const engine: Runner = made\n",
		"subclass":         "import { Engine } from './engine'\nclass Sub extends Engine { run() {} }\nexport const engine = new Sub()\n",
	} {
		t.Run(name, func(t *testing.T) {
			e := indexed(t, map[string]string{
				"engine.ts": tsInstanceEngine,
				"other.ts":  "export class Other { run() {} }\nexport interface Runner { run(): void }\n",
				"app.ts":    app,
				"use.ts":    "import { engine } from './app'\nexport function a() { engine.run() }\n",
			})
			text := compactText(t, e, core.QueryRequest{Action: "callers", Query: "engine.ts::Engine.run"})
			if strings.Contains(text, " a calls") {
				t.Errorf("certain caller:\n%s", text)
			}
		})
	}
}

// A CommonJS property may be set again, so it is no sure instance.
func TestScriptCallersOnAssignedExport(t *testing.T) {
	const head = "const { Engine } = require('./engine')\n"
	for name, app := range map[string]string{
		"set again":  head + "exports.engine = new Engine()\nexports.engine = make()\n",
		"held again": head + "const held = new Engine()\nmodule.exports.engine = held\nmodule.exports.engine = make()\n",
	} {
		t.Run(name, func(t *testing.T) {
			e := indexed(t, map[string]string{
				"engine.ts": tsInstanceEngine,
				"app.js":    app,
				"use.ts":    "import { engine } from './app'\nexport function a() { engine.run() }\n",
			})
			text := compactText(t, e, core.QueryRequest{Action: "callers", Query: "engine.ts::Engine.run"})
			if strings.Contains(text, " a calls") {
				t.Errorf("certain caller:\n%s", text)
			}
		})
	}
}

// A constant annotated with a class may hold a subclass: the subclass's override
// keeps the call as possible. One that "new C()" sets holds a C and no other.
func TestScriptCallersOfOverrideThroughInstance(t *testing.T) {
	for app, want := range map[string]string{
		"export const engine: Engine = new Sub()\n": "possible=1",
		"export const engine = new Engine()\n":      "0, complete",
	} {
		e := indexed(t, map[string]string{
			"engine.ts": tsInstanceEngine,
			"sub.ts":    "import { Engine } from './engine'\nexport class Sub extends Engine { run() {} }\n",
			"app.ts":    "import { Engine } from './engine'\nimport { Sub } from './sub'\n" + app,
			"use.ts":    "import { engine } from './app'\nexport function a() { engine.run() }\n",
		})
		text := compactText(t, e, core.QueryRequest{Action: "callers", Query: "sub.ts::Sub.run"})
		if !strings.Contains(text, want) {
			t.Errorf("%q: no %q in\n%s", app, want, text)
		}
	}
}

// A static method is no member of an instance: the call runs the method that the
// class chain declares for instances.
func TestScriptInstanceCallSkipsStaticMethod(t *testing.T) {
	e := indexed(t, map[string]string{
		"b.ts": "export class Bs {\n  mSt() {}\n}\n",
		"c.ts": "import { Bs } from './b'\nexport class Cs extends Bs {\n  static mSt() {}\n" +
			"  own() { this.mSt() }\n  static two() { this.mSt() }\n}\n",
		"app.ts": "import { Cs } from './c'\nexport const x = new Cs()\n",
		"use.ts": "import { x } from './app'\nimport { Cs } from './c'\nconst y = new Cs()\n" +
			"export function a() { x.mSt() }\nexport function b() { y.mSt() }\n" +
			"export function c(p: Cs) { p.mSt() }\nexport function d() { new Cs().mSt() }\n" +
			"export function s() { Cs.mSt() }\n",
	})
	base := compactText(t, e, core.QueryRequest{Action: "callers", Query: "b.ts::Bs.mSt"})
	static := compactText(t, e, core.QueryRequest{Action: "callers", Query: "c.ts::Cs.mSt"})
	for _, caller := range []string{" a ", " b ", " c ", " d ", " Cs.own "} {
		if !strings.Contains(base, caller) {
			t.Errorf("instance method: no %q in\n%s", caller, base)
		}
		if strings.Contains(static, caller+"calls") {
			t.Errorf("static method: instance call %q in\n%s", caller, static)
		}
	}
	for _, caller := range []string{" s calls", " Cs.two calls"} {
		if !strings.Contains(static, caller) {
			t.Errorf("static method: no %q in\n%s", caller, static)
		}
	}
}

// Under an annotation of another type than the class built, the compiler names
// the annotation and the run takes the built class: neither answer is closed.
func TestScriptCallersOfInstanceUnderAnotherAnnotation(t *testing.T) {
	const classes = "export class A { mStr() {} }\nexport class B { mStr() {} }\n"
	const head = "import { A, B } from './c'\n"
	for name, app := range map[string]string{
		"direct":      head + "export const x: A = new B()\n",
		"alias":       head + "const made = new B()\nexport const x: A = made\n",
		"default":     head + "const x: A = new B()\nexport default x\n",
		"conditional": head + "export const x: A = Math.random() ? new B() : new A()\n",
		"factory":     head + "const make = () => new B()\nexport const x: A = make()\n",
	} {
		t.Run(name, func(t *testing.T) {
			take := "import { x } from './app'\n"
			if name == "default" {
				take = "import x from './app'\n"
			}
			e := indexed(t, map[string]string{"c.ts": classes, "app.ts": app, "use.ts": take + "export function a() { x.mStr() }\n"})
			for _, class := range []string{"A", "B"} {
				text := compactText(t, e, core.QueryRequest{Action: "callers", Query: "c.ts::" + class + ".mStr"})
				if strings.Contains(text, " a calls") || !strings.Contains(text, "possible=1") {
					t.Errorf("%s.mStr:\n%s", class, text)
				}
			}
		})
	}
}

// A "var" in a block belongs to its function: it hides the import from every
// use there, a plain call and a member call.
func TestScriptBlockVarHidesImport(t *testing.T) {
	for name, block := range map[string]string{
		"if":      "if (o) { var x = o }",
		"pattern": "if (o) { var {x} = o }",
		"try":     "try { var x = o } catch (e) {}",
		"for":     "for (const k of o) { var x = k }",
		"else":    "if (!o) {} else { var x = o }",
		"nested":  "while (o) { switch (o.k) { default: break } if (o) { var x = o; break } }",
		"case":    "switch (o) { case 1: { var x = o } }",
		"default": "switch (o) { default: { var x = o } }",
		"label":   "out: { var x = o }",
		"bare":    "if (o) {}\n  { var x = o }",
		"no semi": "o.go()\n  { var x = o }",
	} {
		t.Run(name, func(t *testing.T) {
			e := indexed(t, map[string]string{
				"c.ts":   "export class C { mVar() {} }\n",
				"app.ts": "import { C } from './c'\nexport const x = new C()\n",
				"f.ts":   "export function x() {}\n",
				"use.ts": "import { x } from './app'\nexport function a(o: any) {\n  " + block + "\n  x.mVar()\n}\n",
				"run.ts": "import { x } from './f'\nexport function b(o: any) {\n  " + block + "\n  x()\n}\n",
			})
			for query, caller := range map[string]string{"c.ts::C.mVar": " a calls", "f.ts::x": " b calls"} {
				if text := compactText(t, e, core.QueryRequest{Action: "callers", Query: query}); strings.Contains(text, caller) {
					t.Errorf("%s certain caller:\n%s", query, text)
				}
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
				"c.ts":   "export class C { mVar() {} }\n",
				"app.ts": "import { C } from './c'\nexport const x = new C()\n",
				"use.ts": "import { x } from './app'\nexport function a(o: any) {\n  " + block + "\n  x.mVar()\n}\n",
			})
			if text := compactText(t, e, core.QueryRequest{Action: "callers", Query: "c.ts::C.mVar"}); !strings.Contains(text, " a calls") {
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

// A "var" or "let" that is given an instance of another class is neither one.
func TestScriptCallersOnRebuiltVariable(t *testing.T) {
	for name, body := range map[string]string{
		"redeclared":    "var x = new A(); if (c) { var x = new B() }",
		"set again":     "var x = new A(); if (c) { x = new B() }",
		"let set again": "let x = new A(); if (c) { x = new B() }",
		"coalesced":     "let x = new A(); x ??= new B()",
	} {
		t.Run(name, func(t *testing.T) {
			possibleOnly(t, "export function a(c: boolean) {\n  "+body+"\n  x.m()\n}\n", "A.m", "B.m")
		})
	}
	for name, body := range map[string]string{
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

func TestScriptCallersOnVariableOfOneClass(t *testing.T) {
	for name, body := range map[string]string{
		"redeclared":     "var x = new A(); if (c) { var x = new A() }",
		"set again":      "let x = new A(); if (c) { x = new A() }",
		"cleared":        "let x = new A(); x.m(); x = null",
		"annotated":      "const x: A = new A()",
		"generic":        "const x: A<string> = new A<string>()",
		"member written": "var x = new A(); x.k = new B()",
	} {
		t.Run(name, func(t *testing.T) {
			e := indexed(t, map[string]string{
				"m.ts":   tsTwoShapes,
				"use.ts": "import { A, B } from './m'\nexport function a(c: boolean) {\n  " + body + "\n  x.m()\n}\n",
			})
			if text := compactText(t, e, core.QueryRequest{Action: "callers", Query: "m.ts::A.m"}); !strings.Contains(text, " a calls") {
				t.Errorf("lost the caller:\n%s", text)
			}
		})
	}
}

// Under another annotation the compiler and the run name different classes.
func TestScriptCallersUnderAnotherAnnotation(t *testing.T) {
	for name, use := range map[string]string{
		"local":  "export function a() {\n  const x: A = new B()\n  x.m()\n}\n",
		"module": "const x: A = new B()\nexport function a() { x.m() }\n",
		"let":    "export function a() {\n  let x: A = new B()\n  x.m()\n}\n",
		"union":  "export function a() {\n  const x: A | undefined = new B()\n  x.m()\n}\n",
	} {
		t.Run(name, func(t *testing.T) {
			possibleOnly(t, use, "A.m", "B.m")
		})
	}
}
