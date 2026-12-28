package index

import (
	"slices"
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
		{"the maker hands on what it writes", "push.ts::makePush", "references", "push.ts::makePush.register", map[string]string{
			"push.ts": plain,
		}},
	})
}

func TestScriptReturnedObjectNotProven(t *testing.T) {
	for name, files := range map[string]map[string]string{
		"a return without the member":   {"push.ts": "export function makePush(x) {\n  if (x) return { other: 1 }\n  return { save() {} }\n}\n"},
		"a return that is not seen":     {"push.ts": "export function makePush(x) {\n  if (x) return x\n  return { save() {} }\n}\n"},
		"a spread after the member":     {"push.ts": "export function makePush(x) {\n  return { save() {}, ...x }\n}\n"},
		"an async function not awaited": {"push.ts": "export async function makePush() {\n  return { save() {} }\n}\n"},
		"the member of the function":    {"push.ts": "export function makePush() {\n  return { save() {} }\n}\n", "app.ts": "import { makePush } from './push'\nexport function run() { makePush.save() }\n"},
		"a variable given twice":        {"push.ts": "export function makePush() {\n  return { save() {} }\n}\n", "app.ts": "import { makePush } from './push'\nexport function run(x) { let p = makePush(); p = x; p.save() }\n"},
	} {
		t.Run(name, func(t *testing.T) {
			st, dir := newCrossTree(t)
			if files["app.ts"] == "" {
				files["app.ts"] = "import { makePush } from './push'\nexport function run() { const p = makePush(); p.save() }\n"
			}
			putFiles(t, dir, files)
			indexTree(t, st, dir)
			if got := targetsFrom(t, st, "app.ts::run", "calls"); slices.ContainsFunc(got, func(q string) bool { return q != "push.ts::makePush" }) {
				t.Fatalf("calls = %v, want the maker only", got)
			}
		})
	}
}
