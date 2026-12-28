package core_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/FreePeak/LeanKG/internal/core"
	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/store"
)

func scriptEngine(t *testing.T) *core.Engine {
	t.Helper()
	return engineOver(t, map[string]string{
		"pot.ts":  "export function brew() {}\nexport function steep() {}\nexport default function grind() {}\n",
		"bar.ts":  "export class Bar { pour() {} }\n",
		"one.ts":  "import mill from './pot'\nexport function one() { mill() }\n",
		"two.ts":  "import { brew } from './pot'\nexport function two() { brew() }\n",
		"open.ts": "import { Bar } from './bar'\nexport function typed(b: Bar) { b.pour() }\nexport function loose(x: any) {\n  x.pour()\n  return x.brew\n}\n",
		"pad.ts":  "import { pad } from 'left-pad'\nexport function wide() { pad('x') }\n",
		// A declared dependency is not the project's.
		"package.json": `{"dependencies": {"left-pad": "1"}}`,
		"skip.mjs":     "steeped()\n",
		"far.ts":       "export function steeped() {}\n",
		"nest.ts":      "import { steep } from './pot'\nexport function outer(el: any) {\n  const later = () => {\n    steep()\n  }\n  el.on(later)\n}\n",
	})
}

// engineOver indexes files and answers over them.
func engineOver(t *testing.T, files map[string]string) *core.Engine {
	t.Helper()
	dir := t.TempDir()
	for name, src := range files {
		if err := os.MkdirAll(filepath.Join(dir, filepath.Dir(name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	st, err := store.OpenBackend(ctx, store.OpenOptions{DBPath: filepath.Join(t.TempDir(), "s.db"), Mode: store.RW})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := index.IndexDir(ctx, st, dir); err != nil {
		t.Fatal(err)
	}
	return core.New(st, core.Options{ProjectDir: dir})
}

// A TypeScript answer is complete only when every use is accounted for.
func TestScriptRelationsSayWhatIsOpen(t *testing.T) {
	e := scriptEngine(t)
	cases := []struct {
		verb, symbol string
		rows         []string
		possible     []string
	}{
		{"callers", "pot.ts::grind", []string{"one.ts::one"}, nil},
		{"callers", "pot.ts::brew", []string{"two.ts::two"}, nil},
		{"callers", "bar.ts::Bar.pour", []string{"open.ts::typed"}, []string{"open.ts:4 | x.pour()"}},
		{"callees", "open.ts::loose", nil, []string{"open.ts:4 | x.pour()"}},
		{"callees", "nest.ts::outer", nil, []string{"nest.ts:4 | steep()"}},
	}
	note := func(verb, symbol, want string) {
		got, err := e.Relations(context.Background(), verb, symbol, 0, 0, "")
		if err != nil || got.Note != want {
			t.Errorf("%s %s: note %q err %v, want %q", verb, symbol, got.Note, err, want)
		}
	}
	note("callees", "pad.ts::wide", "external: left-pad.pad (pad.ts:2)")
	note("callers", "far.ts::steeped", "not searched, not indexed: skip.mjs")
	for _, c := range cases {
		got, err := e.Relations(context.Background(), c.verb, c.symbol, 0, 0, "")
		if err != nil {
			t.Fatalf("%s %s: %v", c.verb, c.symbol, err)
		}
		var rows []string
		for _, r := range got.Rows {
			rows = append(rows, r.Symbol)
		}
		if !slices.Equal(rows, c.rows) || !slices.Equal(got.Possible, c.possible) || got.Unverified {
			t.Errorf("%s %s: rows %v possible %v unverified %v, want rows %v possible %v verified",
				c.verb, c.symbol, rows, got.Possible, got.Unverified, c.rows, c.possible)
		}
	}
}

// A file the parser gives up on, for any reason, breaks "complete" wherever it
// holds the asked name, and no input keeps it busy for long.
func TestScriptUnreadCodeIsNotComplete(t *testing.T) {
	const head = "import { brew } from './pot'\n"
	cases := map[string]string{
		"unterminated template": head + "const s = `abc\nbrew()\n",
		"unterminated comment":  head + "/* abc\nbrew()\n",
		"unterminated string":   head + "const s = 'abc\nbrew()\n",
		"unbalanced brackets":   head + "function f() { g(( }\nbrew()\n",
		"parser panic":          head + "export { brew as",
		"JSX backtracking":      "x = " + strings.Repeat("<a>{", 40) + "brew()",
		"JSX depth":             strings.Repeat("<a>", 40000) + "brew()",
		"type arguments":        strings.Repeat("a<", 100_000) + "brew()",
		"classes":               strings.Repeat("class a ", 40_000) + "brew()",
		"arrows":                strings.Repeat("a=>", 40_000) + "brew()",
		"methods":               "class C {" + strings.Repeat("m() { this.zz() }\n", 20_000) + "} brew(",
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			start := time.Now()
			// Only TypeScript has type arguments.
			bad := "bad.js"
			if name == "type arguments" {
				bad = "bad.ts"
			}
			e := engineOver(t, map[string]string{"pot.ts": "export function brew() {}\n", bad: src})
			got, err := e.Relations(context.Background(), "callers", "pot.ts::brew", 0, 0, "")
			if err != nil {
				t.Fatal(err)
			}
			if !got.Unverified && got.PossibleTotal == 0 && len(got.Rows) == 0 {
				t.Errorf("answered complete and empty: note %q", got.Note)
			}
			if !got.Unverified || !strings.Contains(got.Note, bad) {
				t.Errorf("unverified %v note %q, want %s named", got.Unverified, got.Note, bad)
			}
			if d := time.Since(start); d > 10*time.Second {
				t.Errorf("took %v", d)
			}
		})
	}
}

// openCase is a use that must not be missing from a complete answer: it is an
// edge or a possible site.
type openCase struct {
	name   string
	symbol string
	sites  []string // "<file>:<line>" of each use
	files  map[string]string
}

func checkListed(t *testing.T, cases []openCase) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := engineOver(t, c.files).Relations(context.Background(), "callers", c.symbol, 0, 0, "")
			if err != nil {
				t.Fatal(err)
			}
			var seen []string
			for _, r := range got.Rows {
				for _, line := range r.Lines {
					seen = append(seen, fmt.Sprintf("%s:%d", r.File, line))
				}
			}
			for _, s := range got.Possible {
				site, _, _ := strings.Cut(s, " | ")
				seen = append(seen, site)
			}
			for _, site := range c.sites {
				if !slices.Contains(seen, site) && !got.Unverified {
					t.Errorf("%s: %s is missing from a complete answer: rows %v possible %v", c.symbol, site, got.Rows, got.Possible)
				}
			}
		})
	}
}

// A call bound to a class may run a method of a class that extends or
// implements it.
func TestScriptCallsThroughABaseClass(t *testing.T) {
	checkListed(t, []openCase{
		{"parameter typed by the base", "sub.ts::Sub.run", []string{"f.ts:2"}, map[string]string{
			"base.ts": "export class Base { run() {} }\n",
			"sub.ts":  "import { Base } from './base'\nexport class Sub extends Base { run() {} }\n",
			"f.ts":    "import { Base } from './base'\nexport function f(b: Base) { b.run() }\n",
		}},
		{"template method, abstract", "impl.ts::Impl.step", []string{"a.ts:3"}, map[string]string{
			"a.ts":    "export abstract class A {\n  abstract step(): void\n  go() { this.step() }\n}\n",
			"impl.ts": "import { A } from './a'\nexport class Impl extends A { step() {} }\n",
		}},
		{"template method, overridden", "impl.ts::Impl.step", []string{"a.ts:3"}, map[string]string{
			"a.ts":    "export class A {\n  step() {}\n  go() { this.step() }\n}\n",
			"impl.ts": "import { A } from './a'\nexport class Mid extends A {}\nexport class Impl extends Mid { step() {} }\n",
		}},
		{"injected abstract class", "sql.ts::SqlRepo.save", []string{"svc.ts:4"}, map[string]string{
			"repo.ts": "export abstract class Repo { abstract save(): void }\n",
			"sql.ts":  "import { Repo } from './repo'\nexport class SqlRepo extends Repo { save() {} }\n",
			"svc.ts":  "import { Repo } from './repo'\nexport class Svc {\n  constructor(private repo: Repo) {}\n  add() { this.repo.save() }\n}\n",
		}},
		{"injected implemented class", "sql.ts::SqlRepo.save", []string{"svc.ts:4"}, map[string]string{
			"repo.ts": "export class Repo { save() {} }\n",
			"sql.ts":  "import { Repo } from './repo'\nexport class SqlRepo implements Comparable<string, number>, Repo { save() {} }\n",
			"svc.ts":  "import { Repo } from './repo'\nexport class Svc {\n  constructor(private repo: Repo) {}\n  add() { this.repo.save() }\n}\n",
		}},
		{"base made by a mixin", "sub.ts::Sub.run", []string{"f.ts:2"}, map[string]string{
			"base.ts": "export class Base { run() {} }\nexport function mix(b: any) { return b }\n",
			"sub.ts":  "import { Base, mix } from './base'\nexport class Sub extends mix(Base) { run() {} }\n",
			"f.ts":    "import { Base } from './base'\nexport function f(b: Base) { b.run() }\n",
		}},
	})
}

// A member the resolver does not find on a value of the project is unknown,
// not absent.
func TestScriptMemberNotFoundIsOpen(t *testing.T) {
	lib := "export function foo() {}\n"
	checkListed(t, []openCase{
		{"shorthand property", "lib.ts::foo", []string{"app.ts:3"}, map[string]string{
			"lib.ts": lib,
			"app.ts": "import { foo } from './lib'\nconst api = { foo, other() {} }\nexport function run() { api.foo() }\n",
		}},
		{"spread", "lib.ts::base.foo", []string{"app.ts:3"}, map[string]string{
			"lib.ts": "export const base = { foo() {} }\n",
			"app.ts": "import { base } from './lib'\nconst api = { ...base, other() {} }\nexport function run() { api.foo() }\n",
		}},
		{"mixin base", "lib.ts::B.foo", []string{"app.ts:3"}, map[string]string{
			"lib.ts": "export class B { foo() {} }\nexport function mix(b: any) { return b }\n",
			"app.ts": "import { B, mix } from './lib'\nclass A extends mix(B) {\n  go() { this.foo() }\n}\n",
		}},
	})
}

// A target exported under another name is used under that name.
func TestScriptRenamedExportsAreSearched(t *testing.T) {
	lib := "export function target() {}\n"
	use := "export function f(m: any) {\n  m.renamed()\n  return import('./barrel').then((n) => n.renamed())\n}\n"
	sites := []string{"use.ts:2", "use.ts:3"}
	checkListed(t, []openCase{
		{"renaming barrel", "a.ts::target", sites, map[string]string{
			"a.ts": lib, "barrel.ts": "export { target as renamed } from './a'\n", "use.ts": use,
		}},
		{"two renames", "a.ts::target", sites, map[string]string{
			"a.ts": lib, "mid.ts": "export { target as other } from './a'\n",
			"barrel.ts": "export { other as renamed } from './mid'\n", "use.ts": use,
		}},
		{"default passed on", "a.ts::target", sites, map[string]string{
			"a.ts": "export default function target() {}\n", "barrel.ts": "export { default as renamed } from './a'\n", "use.ts": use,
		}},
		{"imported then exported", "a.ts::target", sites, map[string]string{
			"a.ts": lib, "barrel.ts": "import { target as t } from './a'\nexport { t as renamed }\n", "use.ts": use,
		}},
		{"default member", "a.ts::target", []string{"use.ts:2"}, map[string]string{
			"a.ts": "export default function target() {}\n", "use.ts": "export function f(m: any) {\n  m.default()\n}\n",
		}},
	})
}

// An import that only looks like a package stays open unless a package.json
// declares it, and files of a type that is not indexed are named.
func TestScriptImportsThatOnlyLookExternal(t *testing.T) {
	lib := "export function target() {}\n"
	call := "import { target } from '@app/a'\nexport function run() { target() }\n"
	checkListed(t, []openCase{
		{"paths from a package's tsconfig", "lib/a.ts::target", []string{"web/use.ts:2"}, map[string]string{
			"lib/a.ts": lib, "web/use.ts": call,
			"web/package.json":  `{"devDependencies": {"@repo/tsconfig": "1"}}`,
			"web/tsconfig.json": `{"extends": "@repo/tsconfig/base.json"}`,
		}},
		{"bundler alias", "lib/a.ts::target", []string{"web/use.ts:2"}, map[string]string{
			"lib/a.ts": lib, "web/use.ts": strings.Replace(call, "@app/a", "shared/a", 1),
			"package.json": `{"dependencies": {"left-pad": "1"}}`,
		}},
		{"vue importer", "a.ts::target", []string{"App.vue:3"}, map[string]string{
			"a.ts": lib, "App.vue": "<script setup lang=\"ts\">\nimport { target } from './a'\ntarget()\n</script>\n",
		}},
	})
}

// A member of a returned object that is written again, by whatever means, is no
// certain call of the first function, and the function written there does not
// say "complete" without that call.
func TestScriptWrittenMemberStaysOpen(t *testing.T) {
	const head = "function real() {}\nfunction fake() {}\n"
	built := func(body string) string { return head + "export function makePush(c, key) {\n" + body + "\n}\n" }
	plain := built("  return { save: real }")
	// The other value holds fake under the same name.
	other := plain + "export function alt() { return { save: fake } }\n"
	run := func(body string) string {
		return "import { makePush, alt } from './push'\nexport function run(c) { " + body + " }\n"
	}
	call := run("const p = makePush(); p.save()")
	answer := func(t *testing.T, e *core.Engine, name string) (certain bool, possible int) {
		t.Helper()
		got, err := e.Relations(context.Background(), "callers", "push.ts::"+name, 0, 0, "")
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range got.Rows {
			certain = certain || r.Symbol == "app.ts::run" && r.Rel == "calls"
		}
		return certain, got.PossibleTotal
	}
	for name, c := range map[string]struct{ push, app string }{
		"a pattern after a condition": {other, run("let p = makePush(); if (c) [p] = [alt()]; p.save()")},
		"a pattern after else":        {other, run("let p = makePush(); if (c) c(); else [p] = [alt()]; p.save()")},
		"a written alias":             {built("  const api = { save: real }\n  const same = api\n  same.save = fake\n  return api"), call},
		"a written alias of an alias": {built("  const api = { save: real }\n  const a = api\n  const b = a;\n  b.save = fake\n  return api"), call},
		"a written alias of a variable": {plain,
			"import { makePush } from './push'\nimport { other } from './other'\nexport function run() { const p = makePush(); const q = p; q.save = other; p.save() }\n"},
		"defineProperty":   {built("  const api = { save: real }\n  Object.defineProperty(api, 'save', { value: fake })\n  return api"), call},
		"Reflect.set":      {built("  const api = { save: real }\n  Reflect.set(api, 'save', fake)\n  return api"), call},
		"a computed key":   {built("  const api = { save: real }\n  api['save'] = fake\n  return api"), call},
		"this in a member": {built("  const api = { save: real, swap() { this.save = fake } }\n  return api"), call},
	} {
		t.Run(name, func(t *testing.T) {
			e := engineOver(t, map[string]string{"push.ts": c.push, "app.ts": c.app, "other.ts": "export function other() {}\n"})
			if certain, _ := answer(t, e, "real"); certain {
				t.Error("run is a certain caller of real")
			}
			if _, possible := answer(t, e, "fake"); possible == 0 && !strings.Contains(c.app, "other") {
				t.Error("fake says complete")
			}
		})
	}
	for name, push := range map[string]string{
		"an alias only read":            built("  const api = { save: real }\n  const same = api\n  same.save()\n  return api"),
		"another member of this":        built("  const api = { save: real, n: 0, inc() { this.n = 1 } }\n  return api"),
		"an index of a call result":     built("  const api = { save: real }\n  if (c) c()[0] = 1\n  return api"),
		"a property defined on another": built("  const api = { save: real }\n  Object.defineProperty(c, 'save', { value: 1 })\n  return api"),
	} {
		t.Run(name, func(t *testing.T) {
			e := engineOver(t, map[string]string{"push.ts": push, "app.ts": call})
			if certain, _ := answer(t, e, "real"); !certain {
				t.Error("run is not a certain caller of real")
			}
		})
	}
}
