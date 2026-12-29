package index

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

const pushMaker = `import { Effect } from "effect"
const load = () => 1
const helper = () => 2
export const makePush = Effect.gen(function* () {
  return {
    register: Effect.fn("Push.register")(function* () { helper() }),
    list: load,
  }
})
`

const pushTag = `import { Context, Effect, Layer } from "effect"
export class Service extends Context.Service<Service, {}>()("@x/Push") {}
const layer = Layer.effect(
  Service,
  Effect.gen(function* () {
    const result = Service.of({
      get: Effect.fn("Push.get")(function* () {}),
    })
    return result
  }),
)
export * as Push from "./push"
`

type edgeCase struct {
	name, from, rel, to string
	files               map[string]string
}

func checkEdges(t *testing.T, cases []edgeCase) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			st, dir := newCrossTree(t)
			putFiles(t, dir, c.files)
			indexTree(t, st, dir)
			if got := targetsFrom(t, st, c.from, c.rel); !slices.Contains(got, c.to) {
				t.Fatalf("%s from %s = %v, want %s", c.rel, c.from, got, c.to)
			}
		})
	}
}

// A function member of a returned object is what a value set from the function
// calls.
func TestScriptReturnedObjectMembers(t *testing.T) {
	plain := "export function makePush() {\n  return { register() {}, list: () => 1 }\n}\n"
	app := func(body string) string { return "import { makePush } from './push'\n" + body }
	checkEdges(t, []edgeCase{
		{"plain call", "app.ts::run", "calls", "push.ts::makePush.register", map[string]string{
			"push.ts": plain,
			"app.ts":  app("export function run() { const p = makePush(); p.register() }\n"),
		}},
		{"yield of a generator value", "app.ts::run", "calls", "push.ts::makePush.register", map[string]string{
			"push.ts": pushMaker,
			"app.ts":  app("import { Effect } from 'effect'\nexport const run = Effect.fn('run')(function* () {\n  const p = yield* makePush\n  yield* p.register()\n})\n"),
		}},
		{"shorthand alias is one element", "app.ts::run", "calls", "push.ts::load", map[string]string{
			"push.ts": pushMaker,
			"app.ts":  app("export function* run() { const p = yield* makePush; p.list() }\n"),
		}},
		{"destructured after await", "app.ts::run", "calls", "push.ts::makePush.register", map[string]string{
			"push.ts": "export async function makePush() {\n  return { register: async () => {} }\n}\n",
			"app.ts":  app("export async function run() { const { register } = await makePush(); register() }\n"),
		}},
		{"field of this", "app.ts::App.go", "calls", "push.ts::makePush.register", map[string]string{
			"push.ts": plain,
			"app.ts":  app("export class App {\n  p: any\n  constructor() { this.p = makePush() }\n  go() { this.p.register() }\n}\n"),
		}},
		{"exported value", "app.ts::run", "calls", "push.ts::makePush.register", map[string]string{
			"push.ts": plain,
			"one.ts":  "import { makePush } from './push'\nexport const push = makePush()\n",
			"app.ts":  "import { push } from './one'\nexport function run() { push.register() }\n",
		}},
		{"two returns that name one function", "app.ts::run", "calls", "push.ts::save", map[string]string{
			"push.ts": "function save() {}\nexport function makePush(x) {\n  if (x) return { save }\n  return { save: save, other: 1 }\n}\n",
			"app.ts":  app("export function run() { makePush(1).save() }\n"),
		}},
		{"member after a spread", "app.ts::run", "calls", "push.ts::makePush.save", map[string]string{
			"push.ts": "export function makePush(base) {\n  return { ...base, save() {} }\n}\n",
			"app.ts":  app("export function run() { const p = makePush({}); p.save() }\n"),
		}},
		{"alias member", "app.ts::run", "calls", "push.ts::makeOps.clear", map[string]string{
			"push.ts": "export function makeOps() {\n  return { clear() {} }\n}\nexport function makePush() {\n  const ops = makeOps()\n  return { wipe: ops.clear }\n}\n",
			"app.ts":  app("export function run() { const p = makePush(); p.wipe() }\n"),
		}},
		{"the const that the return sees", "app.ts::run", "calls", "push.ts::real", map[string]string{
			"push.ts": "function fake() {}\nfunction real() {}\nexport function makePush(f) {\n  if (f) { const api = { save: fake } }\n  const api = { save: real }\n  return api\n}\n",
			"app.ts":  app("export function run() { makePush(0).save() }\n"),
		}},
		{"another member of a constant written", "app.ts::run", "calls", "push.ts::side.send", map[string]string{
			"push.ts": "export function makePush() {\n  const side = { ready: 0, send() {}, close() {} }\n  side.ready = 1\n  return side\n}\n",
			"app.ts":  app("export function run() { const p = makePush(); p.send() }\n"),
		}},
		{"another member of a plain constant written", "app.ts::run", "calls", "push.ts::real", map[string]string{
			"push.ts": "function real() {}\nexport function makePush(o) {\n  const api = { save: real, tools: o }\n  api.tools = o.more\n  return api\n}\n",
			"app.ts":  app("export function run() { makePush(0).save() }\n"),
		}},
		{"another member of the variable written", "app.ts::run", "calls", "push.ts::makePush.register", map[string]string{
			"push.ts": plain,
			"app.ts":  app("export function run(x) { const p = makePush(); p.on.message = x; p.register() }\n"),
		}},
		{"a parameter default of the same name", "app.ts::run", "calls", "push.ts::makePush.register", map[string]string{
			"push.ts": plain,
			"app.ts":  app("export function run(x) { const p = makePush(); const f = (p = x) => p; p.register() }\n"),
		}},
		{"the maker hands on what it writes", "push.ts::makePush", "references", "push.ts::makePush.register", map[string]string{
			"push.ts": plain,
		}},
	})
}

func TestScriptReturnedObjectNotProven(t *testing.T) {
	for name, files := range map[string]map[string]string{
		"a return without the member":      {"push.ts": "export function makePush(x) {\n  if (x) return { other: 1 }\n  return { save() {} }\n}\n"},
		"a return that is not seen":        {"push.ts": "export function makePush(x) {\n  if (x) return x\n  return { save() {} }\n}\n"},
		"a spread after the member":        {"push.ts": "export function makePush(x) {\n  return { save() {}, ...x }\n}\n"},
		"an async function not awaited":    {"push.ts": "export async function makePush() {\n  return { save() {} }\n}\n"},
		"the member of the function":       {"push.ts": "export function makePush() {\n  return { save() {} }\n}\n", "app.ts": "import { makePush } from './push'\nexport function run() { makePush.save() }\n"},
		"a variable given twice":           {"push.ts": "export function makePush() {\n  return { save() {} }\n}\n", "app.ts": "import { makePush } from './push'\nexport function run(x) { let p = makePush(); p = x; p.save() }\n"},
		"a parameter under an inner const": {"push.ts": "function fake() {}\nexport function makePush(api) {\n  if (api) { const api = { save: fake } }\n  return api\n}\n"},
		"a const of another function":      {"push.ts": "function fake() {}\nconst api = load()\nexport function makePush() {\n  const f = () => { const api = { save: fake } }\n  return api\n}\n"},
		"a member written later":           {"push.ts": "function real() {}\nfunction fake() {}\nexport function makePush() {\n  const api = { save: real }\n  api.save = fake\n  return api\n}\n"},
		"a computed member written later":  {"push.ts": "function real() {}\nfunction fake() {}\nexport function makePush() {\n  const api = { save: real }\n  api['save'] = fake\n  return api\n}\n"},
		"a member given by Object.assign":  {"push.ts": "function real() {}\nfunction fake() {}\nexport function makePush() {\n  const api = { save: real }\n  Object.assign(api, { save: fake })\n  return api\n}\n"},
		"a variable destructured again":    {"push.ts": "export function makePush() {\n  return { save() {} }\n}\n", "app.ts": "import { makePush } from './push'\nexport function run() { let p = makePush()\n  ;[p] = [alt()]\n  p.save() }\n"},
		"a variable destructured by name":  {"push.ts": "export function makePush() {\n  return { save() {} }\n}\n", "app.ts": "import { makePush } from './push'\nexport function run() { let p = makePush(); ({ p } = alt()); p.save() }\n"},
		"a member of the variable written": {"push.ts": "export function makePush() {\n  return { save() {} }\n}\n", "app.ts": "import { makePush } from './push'\nexport function run() { const p = makePush(); p.save = other; p.save() }\n"},
		"a member of the field written":    {"push.ts": "export function makePush() {\n  return { save() {} }\n}\n", "app.ts": "import { makePush } from './push'\nexport class A { p: any\n  run() { this.p = makePush(); this.p.save = other; this.p.save() } }\n"},
		"a destructured name given again":  {"push.ts": "export function makePush() {\n  return { save() {} }\n}\n", "app.ts": "import { makePush } from './push'\nexport function run() { let { save } = makePush(); save = other; save() }\n"},
		"a var given outside its block":    {"push.ts": "export function makePush() {\n  return { save() {} }\n}\n", "app.ts": "import { makePush } from './push'\nexport function run(x) { if (x) { var p = makePush() } else { p = other }\n  p.save() }\n"},
		"a variable of a loop":             {"push.ts": "export function makePush() {\n  return { save() {} }\n}\n", "app.ts": "import { makePush } from './push'\nexport function run(list) { let p = makePush(); for (p of list) p.save() }\n"},
		"a member written through a cast":  {"push.ts": "function real() {}\nfunction fake() {}\nexport function makePush() {\n  const api = { save: real }\n  ;(api as any).save = fake\n  return api\n}\n"},
		"a method of the constant written": {"push.ts": "function fake() {}\nexport function makePush() {\n  const api = { save() {}, n: 0 }\n  api.save = fake\n  return api\n}\n"},
		"a member below the member":        {"push.ts": "export function makeOps() {\n  return { clear() {} }\n}\nexport function makePush() {\n  const ops = makeOps()\n  return { ops }\n}\n", "app.ts": "import { makePush } from './push'\nexport function run(x) { const p = makePush(); p.ops.clear = x; p.ops.clear() }\n"},
		"a member written by key":          {"push.ts": "export function makePush() {\n  return { save() {} }\n}\n", "app.ts": "import { makePush } from './push'\nexport function run(k, x) { const p = makePush(); p[k] = x; p.save() }\n"},
		"one name or another":              {"push.ts": "function real() {}\nfunction fake() {}\nexport function makePush() {\n  const x = { save: real }, y = { save: fake }\n  return x ?? y\n}\n"},
		"one name or another, below":       {"push.ts": "function real() {}\nexport function makePush(y) {\n  const x = { save: real }\n  return x\n    || y\n}\n"},
		"a name or an object":              {"push.ts": "function real() {}\nexport function makePush() {\n  const c = { save: real }\n  return c ? { save() {} } : { save: real }\n}\n"},
		"an object or another value":       {"push.ts": "export function makePush(y) {\n  return { save() {} } && y\n}\n"},
		"a parenthesized object or not":    {"push.ts": "export function makePush(y) {\n  return ({ save() {} }) ?? y\n}\n"},
		"the object of X.of or another":    {"push.ts": "import { Context } from 'effect'\nexport class Api extends Context.Tag('a')<Api, {}>() {}\nexport function makePush(y) {\n  return Api.of({ save() {} }) ?? y\n}\n"},
	} {
		t.Run(name, func(t *testing.T) {
			st, dir := newCrossTree(t)
			if files["app.ts"] == "" {
				files["app.ts"] = "import { makePush } from './push'\nexport function run() { const p = makePush(); p.save() }\n"
			}
			putFiles(t, dir, files)
			indexTree(t, st, dir)
			if got := append(targetsFrom(t, st, "app.ts::run", "calls"), targetsFrom(t, st, "app.ts::A.run", "calls")...); slices.ContainsFunc(got, func(q string) bool { return q != "push.ts::makePush" }) {
				t.Fatalf("calls = %v, want the maker only", got)
			}
		})
	}
}

// A member of a service resolves to the object that its tag is given.
func TestScriptServiceMembers(t *testing.T) {
	use := func(body string) string {
		return "import { Effect } from 'effect'\nimport { Push } from './push'\nexport const run = Effect.fn('run')(function* () {\n" + body + "\n})\n"
	}
	const to = "push.ts::Service.get"
	// A call that is handed nothing that could implement the tag gives it none.
	beside := func(call string) edgeCase {
		return edgeCase{"the tag beside " + call, "app.ts::run", "calls", to, map[string]string{
			"push.ts":  pushTag,
			"other.ts": "import { Effect, Layer } from 'effect'\nimport { Push } from './push'\nimport { dep, makeRuntime, instrument, Reg } from './util'\nconst base = Push.layer.pipe(Layer.provide(dep))\nexport const defaultLayer = base\nclass Name extends Error {}\nexport const f = (db) => " + call + "\n",
			"app.ts":   use("  const s = yield* Push.Service\n  s.get()"),
		}}
	}
	// A helper of the file that only reads the tag gives it nothing, whatever
	// function is handed beside it.
	reader := func(name, helper string) edgeCase {
		return edgeCase{name, "app.ts::run", "calls", to, map[string]string{
			"push.ts":  pushTag,
			"other.ts": "import { Effect, Layer } from 'effect'\nimport { Push } from './push'\nimport { here } from './util'\nexport const make = (push) => {\n" + helper + "\n  return { get: () => from(Push.Service, push, (p) => p.get()) }\n}\n",
			"app.ts":   use("  const s = yield* Push.Service\n  s.get()"),
		}}
	}
	// An object held by a constant of the function around is read where the
	// constant gives it to a tag.
	held := func(name, between string) edgeCase {
		return edgeCase{name, "app.ts::run", "calls", "extra.ts::Extra.set", map[string]string{
			"extra.ts": "import { Context, Effect, Layer } from 'effect'\nexport class Extra extends Context.Tag('e')<Extra, {}>() {}\nexport const second = Layer.effectContext(\n  Effect.gen(function* () {\n    const service = Extra.of({ set: () => 1, other: () => 2 })\n    " + between + "\n    return Context.empty().pipe(Context.add(Extra, service))\n  }),\n)\n",
			"app.ts":   "import { Effect } from 'effect'\nimport { Extra } from './extra'\nexport const run = Effect.fn('run')(function* () {\n  const e = yield* Extra\n  e.set()\n})\n",
		}}
	}
	checkEdges(t, []edgeCase{
		held("a local constant added to a context", ""),
		held("a local constant with another member written", "service.other = () => 3"),
	})
	// A mock layer replaces the members it names; the others die when called.
	mock := func(name, call string) edgeCase {
		return edgeCase{name, "app.ts::run", "calls", to, map[string]string{
			"push.ts":  pushTag,
			"other.ts": "import { Effect, Layer } from 'effect'\nimport { Push } from './push'\nexport const partial = " + call + "\n",
			"app.ts":   use("  const s = yield* Push.Service\n  s.get()"),
		}}
	}
	checkEdges(t, []edgeCase{
		mock("a mock layer that names another member", "Layer.mock(Push.Service, { put: () => 2, done: Effect.void })"),
		mock("a curried mock layer that names another member", "Layer.mock(Push.Service)({ put() { return 2 } })"),
		mock("a mock layer that names nothing", "Layer.mock(Push.Service, {})"),
		reader("a helper of the file that yields the tag", "  const from = <I, S>(service: Effect.Effect<S, never, I>, current: S, use: (service: S) => unknown) => {\n    if (here) return use(current)\n    return Effect.gen(function* () {\n      return use(yield* service)\n    })\n  }"),
		reader("a function of the file that yields the tag", "  function from(service, current, use) {\n    return Effect.gen(function* () {\n      return use(here ? current : yield* service)\n    })\n  }"),
		beside("makeRuntime(Push.Service, defaultLayer)"),
		beside("instrument(Push.Service, 'svc')"),
		beside("new Reg(Push.Service, 1)"),
		beside("console.log('missing', Push.Service)"),
		beside("instrument(Push.Service, db)"),
		{"the tag handed on in the file that declares it", "app.ts::run", "calls", to, map[string]string{
			"push.ts": pushTag + "import { instrument } from './util'\ninstrument(Service, 'svc')\n",
			"app.ts":  use("  const s = yield* Push.Service\n  s.get()"),
		}},
		{"two tags of the file handed together", "app.ts::run", "calls", to, map[string]string{
			"push.ts": pushTag + "import { merge } from './util'\nclass Other extends Context.Tag('o')<Other, {}>() {}\nmerge(Service, Other)\n",
			"app.ts":  use("  const s = yield* Push.Service\n  s.get()"),
		}},
		{"yield the tag", "app.ts::run", "calls", to, map[string]string{
			"push.ts": pushTag,
			"app.ts":  use("  const s = yield* Push.Service\n  yield* s.get()"),
		}},
		{"yield in parentheses", "app.ts::run", "calls", to, map[string]string{
			"push.ts": pushTag,
			"app.ts":  use("  yield* (yield* Push.Service).get()"),
		}},
		{"destructured", "app.ts::run", "calls", to, map[string]string{
			"push.ts": pushTag,
			"app.ts":  use("  const { get } = yield* Push.Service\n  yield* get()"),
		}},
		{"use", "app.ts::run", "calls", to, map[string]string{
			"push.ts": pushTag,
			"app.ts":  use("  yield* Push.Service.use((s) => s.get())"),
		}},
		{"a test layer is no target", "app.ts::run", "calls", to, map[string]string{
			"push.ts":           pushTag,
			"test/push.mock.ts": "import { Effect, Layer } from 'effect'\nimport { Push } from '../push'\nexport const mock = Layer.succeed(Push.Service, Push.Service.of({ get: () => 1 }))\n",
			"app.ts":            use("  const s = yield* Push.Service\n  yield* s.get()"),
		}},
		{"a spread before the member of the given constant", "app.ts::run", "calls", "impl.ts::impl.get", map[string]string{
			"push.ts": "import { Context } from 'effect'\nexport class Service extends Context.Tag('p')<Service, {}>() {}\nexport * as Push from './push'\n",
			"impl.ts": "import { Layer } from 'effect'\nimport { Push } from './push'\nconst base = { get: () => 2 }\nconst impl = { ...base, get: () => 1 }\nexport const layer = Layer.succeed(Push.Service, impl)\n",
			"app.ts":  use("  const s = yield* Push.Service\n  s.get()"),
		}},
		{"its own service provided again", "app.ts::run", "calls", to, map[string]string{
			"push.ts":  pushTag,
			"other.ts": "import { Context, Effect, Layer } from 'effect'\nimport { Push } from './push'\nimport { override } from './util'\nexport const f = (x) => Effect.gen(function* () {\n  const p = yield* Push.Service\n  yield* x.pipe(Effect.provideService(Push.Service, p))\n})\n",
			"app.ts":   use("  const s = yield* Push.Service\n  s.get()"),
		}},
		{"calls that only read the tag", "app.ts::run", "calls", to, map[string]string{
			"push.ts":  pushTag,
			"other.ts": "import { Context, Effect, Layer } from 'effect'\nimport { Push } from './push'\nimport { override } from './util'\nexport const f = (c, x) => [\n  Effect.serviceOption(Push.Service), override(Push.Service), Context.get(c, Push.Service),\n  Effect.map(Push.Service, (p) => p),\n]\n",
			"app.ts":   use("  const s = yield* Push.Service\n  s.get()"),
		}},
		{"a Layer under another name alone", "app.ts::run", "calls", "impl.ts::Service.get", map[string]string{
			"push.ts": "import { Context } from 'effect'\nexport class Service extends Context.Tag('p')<Service, {}>() {}\nexport * as Push from './push'\n",
			"impl.ts": "import * as L from 'effect/Layer'\nimport { Push } from './push'\nexport const l = L.succeed(Push.Service, { get: () => 1 })\n",
			"app.ts":  use("  const s = yield* Push.Service\n  s.get()"),
		}},
		{"a named maker in another file", "app.ts::run", "calls", "impl.ts::make.get", map[string]string{
			"push.ts": "import { Context } from 'effect'\nexport class Service extends Context.Tag('p')<Service, {}>() {}\nexport * as Push from './push'\n",
			"impl.ts": "import { Effect, Layer } from 'effect'\nimport { Push } from './push'\nconst make = Effect.gen(function* () {\n  return { get: () => 1 }\n})\nexport const layer = Layer.effect(Push.Service, make)\n",
			"app.ts":  use("  const s = yield* Push.Service\n  s.get()"),
		}},
	})
}

func TestScriptServiceNotProven(t *testing.T) {
	app := "import { Effect } from 'effect'\nimport { Push } from './push'\nexport function* run() {\n  const s = yield* Push.Service\n  s.get()\n}\n"
	for name, files := range map[string]map[string]string{
		"two real layers": {
			"push.ts":  pushTag,
			"other.ts": "import { Layer } from 'effect'\nimport { Push } from './push'\nexport const other = Layer.succeed(Push.Service, { get: () => 2 })\n",
		},
		"a layer not seen into": {
			"push.ts":  pushTag,
			"other.ts": "import { Layer } from 'effect'\nimport { Push } from './push'\nimport { build } from 'lib'\nexport const other = Layer.effect(Push.Service, build())\n",
		},
		"a service class's default and a layer": {
			"push.ts":  "import { Effect } from 'effect'\nexport class Service extends Effect.Service<Service>()('p', {\n  succeed: { get: () => 1 },\n}) {}\nexport * as Push from './push'\n",
			"other.ts": "import { Layer } from 'effect'\nimport { Push } from './push'\nexport const other = Layer.succeed(Push.Service, { get: () => 2 })\n",
		},
		"a spread after a member of the given constant": {
			"push.ts": "import { Context } from 'effect'\nexport class Service extends Context.Tag('p')<Service, {}>() {}\nexport * as Push from './push'\n",
			"impl.ts": "import { Layer } from 'effect'\nimport { Push } from './push'\nconst overrides = { get: () => 2 }\nconst impl = { get: () => 1, ...overrides }\nexport const layer = Layer.succeed(Push.Service, impl)\n",
		},
		"a spread in a constant given elsewhere": {
			"push.ts":  "import { Context } from 'effect'\nexport class Service extends Context.Tag('p')<Service, {}>() {}\nexport * as Push from './push'\n",
			"impl.ts":  "const overrides = { get: () => 2 }\nexport const impl = { get: () => 1, ...overrides }\n",
			"layer.ts": "import { Layer } from 'effect'\nimport { Push } from './push'\nimport { impl } from './impl'\nexport const layer = Layer.succeed(Push.Service, impl)\n",
		},
		"a member of the given constant written": {
			"push.ts": "import { Context } from 'effect'\nexport class Service extends Context.Tag('p')<Service, {}>() {}\nexport * as Push from './push'\n",
			"impl.ts": "import { Layer } from 'effect'\nimport { Push } from './push'\nconst impl = { get: () => 1 }\nimpl.get = () => 2\nexport const layer = Layer.succeed(Push.Service, impl)\n",
		},
		"a member of the given constant written by a member": {
			"push.ts": "import { Context } from 'effect'\nexport class Service extends Context.Tag('p')<Service, {}>() {}\nexport * as Push from './push'\n",
			"impl.ts": "import { Layer } from 'effect'\nimport { Push } from './push'\nconst impl = { get: () => 1, swap() { this.get = () => 2 } }\nexport const layer = Layer.succeed(Push.Service, impl)\n",
		},
		"a service provided by hand": {
			"push.ts":  pushTag,
			"other.ts": "import { Context, Effect, Layer } from 'effect'\nimport { Push } from './push'\nimport { override } from './util'\nexport const f = (x) => x.pipe(Effect.provideService(Push.Service, { get: () => 2 }))\n",
		},
		"a service provided by hand, data first": {
			"push.ts":  pushTag,
			"other.ts": "import { Context, Effect, Layer } from 'effect'\nimport { Push } from './push'\nimport { override } from './util'\nexport const f = (x) => Effect.provideService(x, Push.Service, { get: () => 2 })\n",
		},
		"a parameter provided as the service": {
			"push.ts":  pushTag,
			"other.ts": "import { Context, Effect, Layer } from 'effect'\nimport { Push } from './push'\nimport { override } from './util'\nexport const f = (db, x) => x.pipe(Effect.provideService(Push.Service, db))\n",
		},
		"a context that holds the service": {
			"push.ts":  pushTag,
			"other.ts": "import { Context, Effect, Layer } from 'effect'\nimport { Push } from './push'\nimport { override } from './util'\nexport const f = (c) => Context.add(c, Push.Service, { get: () => 2 })\n",
		},
		"a Layer under another name": {
			"push.ts":  pushTag,
			"other.ts": "import * as L from 'effect/Layer'\nimport { Push } from './push'\nexport const l = L.succeed(Push.Service, { get: () => 2 })\n",
		},
		"a curried mock layer that names the member": {
			"push.ts":  pushTag,
			"other.ts": "import { Layer } from 'effect'\nimport { Push } from './push'\nexport const l = Layer.mock(Push.Service)({ put: () => 1, get() { return 2 } })\n",
		},
		"a local constant with the member written": {
			"push.ts":  pushTag,
			"other.ts": "import { Context, Effect, Layer } from 'effect'\nimport { Push } from './push'\nexport const f = (c) => {\n  const service = { get: () => 2 }\n  service.get = () => 3\n  return Context.add(c, Push.Service, service)\n}\n",
		},
		"a local constant of another object": {
			"push.ts":  pushTag,
			"other.ts": "import { Context, Effect, Layer } from 'effect'\nimport { Push } from './push'\nexport const f = (c) => {\n  const service = { get: () => 2 }\n  return Context.add(c, Push.Service, service)\n}\n",
		},
		"a parameter that hides a local constant": {
			"push.ts":  pushTag,
			"other.ts": "import { Context, Effect, Layer } from 'effect'\nimport { Push } from './push'\nexport const f = (c) => {\n  const service = Push.Service.of({ get: () => 2 })\n  return (service) => Context.add(c, Push.Service, service)\n}\n",
		},
		"a mock layer with a spread": {
			"push.ts":  pushTag,
			"other.ts": "import { Layer } from 'effect'\nimport { Push } from './push'\nimport { rest } from './util'\nexport const l = Layer.mock(Push.Service, { put: () => 2, ...rest })\n",
		},
		"a mock layer with a computed key": {
			"push.ts":  pushTag,
			"other.ts": "import { Layer } from 'effect'\nimport { Push } from './push'\nimport { key } from './util'\nexport const l = Layer.mock(Push.Service, { [key]: () => 2 })\n",
		},
		"a mock layer of a name": {
			"push.ts":  pushTag,
			"other.ts": "import { Layer } from 'effect'\nimport { Push } from './push'\nimport { fake } from './util'\nexport const l = Layer.mock(Push.Service, fake)\n",
		},
		"a mock layer of an object or another": {
			"push.ts":  pushTag,
			"other.ts": "import { Layer } from 'effect'\nimport { Push } from './push'\nimport { fake } from './util'\nexport const l = Layer.mock(Push.Service, { put: () => 2 } || fake)\n",
		},
		"a Layer constructor that is not read": {
			"push.ts":  pushTag,
			"other.ts": "import { Context, Effect, Layer } from 'effect'\nimport { Push } from './push'\nimport { override } from './util'\nexport const l = Layer.mock(Push.Service, { get: () => 2 })\n",
		},
		"a helper of the file that hands the tag on": {
			"push.ts":  pushTag,
			"other.ts": "import { Effect, Layer } from 'effect'\nimport { Push } from './push'\nimport { override } from './util'\nconst from = (service, use) => override(service, use)\nexport const l = from(Push.Service, () => ({ get: () => 2 }))\n",
		},
		"a helper of the file that provides the tag": {
			"push.ts":  pushTag,
			"other.ts": "import { Effect, Layer } from 'effect'\nimport { Push } from './push'\nconst from = (service, use) => Effect.gen(function* () {\n  const s = yield* service\n  return use(s).pipe(Effect.provideService(service, use()))\n})\nexport const l = from(Push.Service, () => ({ get: () => 2 }))\n",
		},
		"a helper of the file given the tag by spread": {
			"push.ts":  pushTag,
			"other.ts": "import { Effect, Layer } from 'effect'\nimport { Push } from './push'\nimport { rest, override } from './util'\nfunction from(a, service, use) {\n  return Effect.gen(function* () { return yield* a })\n}\nexport const l = from(...rest, Push.Service, () => ({ get: () => 2 }))\n",
		},
		"a helper of the file whose default hands the tag on": {
			"push.ts":  pushTag,
			"other.ts": "import { Effect, Layer } from 'effect'\nimport { Push } from './push'\nimport { override } from './util'\nconst from = (service, use, l = override(service, use)) => l\nexport const l = from(Push.Service, () => ({ get: () => 2 }))\n",
		},
		"a helper that is a name of another": {
			"push.ts":  pushTag,
			"other.ts": "import { Effect, Layer } from 'effect'\nimport { Push } from './push'\nimport { override } from './util'\nconst from = override\nexport const l = from(Push.Service, () => ({ get: () => 2 }))\n",
		},
		"a helper of the project": {
			"push.ts":  pushTag,
			"other.ts": "import { Context, Effect, Layer } from 'effect'\nimport { Push } from './push'\nimport { override } from './util'\nexport const l = override(Push.Service, { get: () => 2 })\n",
		},
		"a helper given a constant of the file": {
			"push.ts":  pushTag,
			"other.ts": "import { Effect, Layer } from 'effect'\nimport { Push } from './push'\nimport { override } from './util'\nconst impl = { get: 1 }\nexport const l = override(Push.Service, impl)\n",
		},
		"a helper given a function": {
			"push.ts":  pushTag,
			"other.ts": "import { Effect, Layer } from 'effect'\nimport { Push } from './push'\nimport { override } from './util'\nexport const l = override(Push.Service, () => ({ get: () => 2 }))\n",
		},
		"a helper given a function of the file": {
			"push.ts":  pushTag,
			"other.ts": "import { Effect, Layer } from 'effect'\nimport { Push } from './push'\nimport { override } from './util'\nfunction fake() { return { get: () => 2 } }\nexport const l = override(Push.Service, fake)\n",
		},
		"a helper given an instance": {
			"push.ts":  pushTag,
			"other.ts": "import { Effect, Layer } from 'effect'\nimport { Push } from './push'\nimport { override, Fake } from './util'\nconst fake = new Fake()\nexport const l = override(Push.Service, fake)\n",
		},
		"a helper given an object set later": {
			"push.ts":  pushTag,
			"other.ts": "import { Effect, Layer } from 'effect'\nimport { Push } from './push'\nimport { override } from './util'\nlet fake\nfake = { get: () => 2 }\nexport const l = override(Push.Service, fake)\n",
		},
		"a helper given the tag after the object": {
			"push.ts":  pushTag,
			"other.ts": "import { Effect, Layer } from 'effect'\nimport { Push } from './push'\nimport { override } from './util'\nexport const l = override({ get: () => 2 })(Push.Service)\n",
		},
		"a curried helper of the project": {
			"push.ts":  pushTag,
			"other.ts": "import { Context, Effect, Layer } from 'effect'\nimport { Push } from './push'\nimport { override } from './util'\nexport const l = override(Push.Service)({ get: () => 2 })\n",
		},
		"a given constant of another file written here": {
			"push.ts":  "import { Context } from 'effect'\nexport class Service extends Context.Tag('p')<Service, {}>() {}\nexport * as Push from './push'\n",
			"impl.ts":  "export const impl = { get: () => 1 }\n",
			"layer.ts": "import { Layer } from 'effect'\nimport { Push } from './push'\nimport { impl } from './impl'\nimpl.get = () => 2\nexport const layer = Layer.succeed(Push.Service, impl)\n",
		},
		"a service provided to the tag alone": {
			"push.ts":  pushTag,
			"other.ts": "import { Effect } from 'effect'\nimport { Push } from './push'\nexport const f = Effect.provideService(Push.Service)({ get: () => 2 })\n",
		},
		"no tag of the library": {
			"push.ts": "import { Context } from './context'\nexport class Service extends Context.Service() {}\nimport { Layer } from 'effect'\nexport const l = Layer.succeed(Service, { get: () => 1 })\nexport * as Push from './push'\n",
		},
	} {
		t.Run(name, func(t *testing.T) {
			st, dir := newCrossTree(t)
			files["app.ts"] = app
			putFiles(t, dir, files)
			indexTree(t, st, dir)
			if got := targetsFrom(t, st, "app.ts::run", "calls"); len(got) != 0 {
				t.Fatalf("calls = %v, want none", got)
			}
		})
	}
}

// A change to what a tag is given reaches the files that use it, as a first
// index would.
func TestScriptServiceRelinkedOnChange(t *testing.T) {
	st, dir := newCrossTree(t)
	putFiles(t, dir, map[string]string{
		"push.ts": pushTag,
		"app.ts":  "import { Effect } from 'effect'\nimport { Push } from './push'\nexport function* run() {\n  const s = yield* Push.Service\n  s.get()\n}\n",
	})
	indexTree(t, st, dir)
	putFiles(t, dir, map[string]string{"other.ts": "export const x = 1\n"})
	indexTree(t, st, dir)
	second := "import { Layer } from 'effect'\nimport { Push } from './push'\nexport const other = Layer.succeed(Push.Service, { get: () => 2 })\n"
	putFiles(t, dir, map[string]string{"other.ts": second})
	indexTree(t, st, dir)
	if got := targetsFrom(t, st, "app.ts::run", "calls"); len(got) != 0 {
		t.Fatalf("calls with two layers = %v, want none", got)
	}
	putFiles(t, dir, map[string]string{"other.ts": "export const x = 2\n"})
	indexTree(t, st, dir)
	if got := targetsFrom(t, st, "app.ts::run", "calls"); !slices.Contains(got, "push.ts::Service.get") {
		t.Fatalf("calls with one layer again = %v", got)
	}
}

// A write of a member of an exported value reaches the files that use it.
func TestScriptWrittenMemberRelinkedOnChange(t *testing.T) {
	st, dir := newCrossTree(t)
	one := "import { makePush } from './push'\nexport const push = makePush()\n"
	putFiles(t, dir, map[string]string{
		"push.ts": "export function makePush() {\n  return { save() {} }\n}\n",
		"one.ts":  one,
		// In a folder of its own: a change beside it would read it again anyway.
		"web/app.ts": "import { push } from '../one'\nexport function run() { push.save() }\n",
	})
	indexTree(t, st, dir)
	if got := targetsFrom(t, st, "web/app.ts::run", "calls"); !slices.Contains(got, "push.ts::makePush.save") {
		t.Fatalf("calls = %v", got)
	}
	putFiles(t, dir, map[string]string{"one.ts": one + "push.save = undefined\n"})
	indexTree(t, st, dir)
	if got := targetsFrom(t, st, "web/app.ts::run", "calls"); len(got) != 0 {
		t.Fatalf("calls with the member written = %v, want none", got)
	}
}

// A member of a returned object is reached through the object: a name another
// language spells in the same directory is not it.
func TestScriptReturnedMemberIsNoNameOfItsDirectory(t *testing.T) {
	st, dir := newCrossTree(t)
	putFiles(t, dir, map[string]string{
		"push.ts": "export function makePush() {\n  return { register() {} }\n}\n",
		"run.py":  "def run():\n    register()\n",
	})
	indexTree(t, st, dir)
	if got := targetsFrom(t, st, "run.py::run", "calls"); slices.Contains(got, "push.ts::makePush.register") {
		t.Fatalf("calls = %v", got)
	}
}

// An object constant inside a function written in a returned object keeps the
// name it had.
func TestScriptReturnedMemberRenamesNothing(t *testing.T) {
	st, dir := newCrossTree(t)
	putFiles(t, dir, map[string]string{
		"push.ts": "export function make() {\n  return {\n    subscribe() {\n      const subscriber = { push() {} }\n      return subscriber\n    },\n  }\n}\n",
	})
	indexTree(t, st, dir)
	mustFind(t, st, "push.ts::make.subscriber")
	mustFind(t, st, "push.ts::make.subscribe")
}

// "this" in an object that a method builds stays the class's.
func TestScriptThisInAReturnedObjectIsTheClass(t *testing.T) {
	st, dir := newCrossTree(t)
	putFiles(t, dir, map[string]string{
		"app.ts": "export class View {\n  shown() {}\n  host() {\n    const make = () => ({ visible: () => this.shown() })\n    return make()\n  }\n}\n",
	})
	indexTree(t, st, dir)
	if got := targetsFrom(t, st, "app.ts::make.visible", "calls"); !slices.Contains(got, "app.ts::View.shown") {
		t.Fatalf("calls = %v", got)
	}
}

// The definition that gives a tag its object hands its functions on.
func TestScriptLayerHandsOnItsMembers(t *testing.T) {
	st, dir := newCrossTree(t)
	putFiles(t, dir, map[string]string{
		"push.ts": "import { Context, Effect, Layer } from 'effect'\nexport class Service extends Context.Service<Service, {}>()('p') {}\nexport function makeLayer() {\n  return Layer.succeed(Service, {\n    get: () => 1,\n  })\n}\n",
	})
	indexTree(t, st, dir)
	if got := targetsFrom(t, st, "push.ts::makeLayer", "references"); !slices.Contains(got, "push.ts::Service.get") {
		t.Fatalf("references = %v", got)
	}
}

// Members written on one line hold each other by no line: a constant given to
// a tag hands them on, and none of them another.
func TestScriptMembersOnOneLineHandNothingOn(t *testing.T) {
	st, dir := newCrossTree(t)
	putFiles(t, dir, map[string]string{
		"push.ts": "import { Context } from 'effect'\nexport class Extra extends Context.Tag('e')<Extra, {}>() {}\nexport function make() {\n  const impl = { set: () => 1, other: () => 2 }\n  return Context.make(Extra, impl)\n}\n",
	})
	indexTree(t, st, dir)
	for _, from := range []string{"push.ts::impl.set", "push.ts::impl.other"} {
		if got := targetsFrom(t, st, from, "references"); len(got) != 0 {
			t.Fatalf("references from %s = %v, want none", from, got)
		}
	}
	if got := targetsFrom(t, st, "push.ts::make.impl", "references"); !slices.Contains(got, "push.ts::impl.set") {
		t.Fatalf("references from the constant = %v", got)
	}
}

// An object that holds an instance gives the instance, not its class.
func TestScriptReturnedInstanceIsNotItsClass(t *testing.T) {
	st, dir := newCrossTree(t)
	putFiles(t, dir, map[string]string{
		"make.ts": "export class Job {\n  run() {}\n}\nexport function make() {\n  const job = new Job()\n  return { job }\n}\n",
		"app.ts":  "import { make } from './make'\nexport function use(x: unknown) {}\nexport function run() {\n  const { job } = make()\n  use(job)\n}\nexport function go() {\n  const { job } = make()\n  job.run()\n}\n",
	})
	indexTree(t, st, dir)
	if got := targetsFrom(t, st, "app.ts::run", "references"); slices.Contains(got, "make.ts::Job") {
		t.Fatalf("references = %v", got)
	}
	if got := targetsFrom(t, st, "app.ts::go", "calls"); !slices.Contains(got, "make.ts::Job.run") {
		t.Fatalf("calls = %v", got)
	}
}

// The parameter of a "use" callback registers no body again: what is read after
// many such callbacks is still found.
func TestScriptLayerAfterUseCallbacks(t *testing.T) {
	st, dir := newCrossTree(t)
	var src strings.Builder
	src.WriteString("import { Context, Layer } from 'effect'\nexport class Svc extends Context.Tag('s')<Svc, {}>() {}\n")
	for i := range 20 {
		fmt.Fprintf(&src, "export const a%d = () => Svc.use((x) => x.save())\n", i)
	}
	src.WriteString("export const layer = Layer.sync(Svc, () => {\n  return { save: () => 1 }\n})\n")
	putFiles(t, dir, map[string]string{"app.ts": src.String()})
	indexTree(t, st, dir)
	for i := range 20 {
		from := fmt.Sprintf("app.ts::a%d", i)
		if got := targetsFrom(t, st, from, "calls"); !slices.Contains(got, "app.ts::Svc.save") {
			t.Fatalf("calls from %s = %v", from, got)
		}
	}
}

// A tag that is given an object holding an instance gives the instance: its
// methods are called through the service, and handing it on is no use of its
// class.
func TestScriptServiceHoldsAnInstance(t *testing.T) {
	st, dir := newCrossTree(t)
	putFiles(t, dir, map[string]string{
		"make.ts": "import { Context, Layer } from 'effect'\nexport class Job {\n  run() {}\n}\nexport class Svc extends Context.Tag('s')<Svc, {}>() {}\nconst worker = new Job()\nexport const layer = Layer.succeed(Svc, { worker })\n",
		"app.ts":  "import { Effect } from 'effect'\nimport { Svc } from './make'\nexport function use(x: unknown) {}\nexport function* run() {\n  const { worker } = yield* Svc\n  use(worker)\n}\nexport function* go() {\n  const { worker } = yield* Svc\n  worker.run()\n}\nexport function* chain() {\n  const s = yield* Svc\n  s.worker.run()\n}\n",
	})
	indexTree(t, st, dir)
	check := func() {
		t.Helper()
		if got := targetsFrom(t, st, "app.ts::run", "references"); slices.Contains(got, "make.ts::Job") {
			t.Fatalf("references = %v", got)
		}
		for _, from := range []string{"app.ts::go", "app.ts::chain"} {
			if got := targetsFrom(t, st, from, "calls"); !slices.Contains(got, "make.ts::Job.run") {
				t.Fatalf("calls from %s = %v", from, got)
			}
		}
	}
	check()
	// A later run reads the places it recorded.
	putFiles(t, dir, map[string]string{"app.ts": "import { Effect } from 'effect'\nimport { Svc } from './make'\nexport function use(x: unknown) {}\nexport function* run() {\n  const { worker } = yield* Svc\n  use(worker)\n}\nexport function* go() {\n  const { worker } = yield* Svc\n  worker.run()\n}\nexport function* chain() {\n  const s = yield* Svc\n  s.worker.run()\n}\n// changed\n"})
	indexTree(t, st, dir)
	check()
}

// What a test or a mock gives a tag is not what the project runs: the test
// paths that search and scope use, and the two places of a mock.
func TestScriptStandInProviders(t *testing.T) {
	for rel, standIn := range map[string]bool{
		"test/push.ts": true, "src/push.test.tsx": true, "src/spec/push.ts": true,
		"src/push.mock.ts": true, "src/__mocks__/push.ts": true,
		"src/mocks/push.ts": true, "src/fake.ts": true, "src/push/mock.ts": true,
		"Tests/push.ts": true, "src/Mocks/push.ts": true, "fixtures/push.ts": true,
		"src/contest.ts": false, "src/fakes.ts": false, "src/mockup.ts": false,
	} {
		t.Run(rel, func(t *testing.T) {
			st, dir := newCrossTree(t)
			up := strings.Repeat("../", strings.Count(rel, "/"))
			putFiles(t, dir, map[string]string{
				"push.ts": pushTag,
				rel:       "import { Layer } from 'effect'\nimport { Push } from './" + up + "push'\nexport const other = Layer.succeed(Push.Service, { get: () => 2 })\n",
				"app.ts":  "import { Effect } from 'effect'\nimport { Push } from './push'\nexport function* run() {\n  const s = yield* Push.Service\n  s.get()\n}\n",
			})
			indexTree(t, st, dir)
			if got := targetsFrom(t, st, "app.ts::run", "calls"); slices.Contains(got, "push.ts::Service.get") != standIn {
				t.Fatalf("calls = %v, stand-in %v", got, standIn)
			}
		})
	}
}
