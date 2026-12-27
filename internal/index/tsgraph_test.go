package index

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// Each case is one way TypeScript or JavaScript names the function it uses; the
// edge must run from the using element to the defining one.
func TestScriptUsesResolve(t *testing.T) {
	lib := "export function brew(n: number) { return n }\nexport default function grind() {}\n"
	cases := []struct {
		name, from, rel, to string
		files               map[string]string
	}{
		{"default and renamed import", "app.ts::run", "calls", "lib/pot.ts::grind", map[string]string{
			"lib/pot.ts": lib,
			"app.ts":     "import mill, { brew as make } from './lib/pot'\nexport function run() { mill(); make(1) }\n",
		}},
		{"renamed import target", "app.ts::run", "calls", "lib/pot.ts::brew", map[string]string{
			"lib/pot.ts": lib,
			"app.ts":     "import { brew as make } from './lib/pot'\nexport function run() { make(1) }\n",
		}},
		{"re-export through an index file", "app.ts::run", "calls", "lib/pot.ts::brew", map[string]string{
			"lib/pot.ts":   lib,
			"lib/index.ts": "export * from './pot'\nexport { default as mill } from './pot'\n",
			"app.ts":       "import { brew } from './lib'\nexport function run() { brew(1) }\n",
		}},
		{"tsconfig path alias behind references", "src/app.ts::run", "calls", "src/lib/pot.ts::brew", map[string]string{
			"tsconfig.json":     `{ "files": [], "references": [{ "path": "./tsconfig.app.json" }] }`,
			"tsconfig.app.json": "{\n // aliases\n \"compilerOptions\": { \"paths\": { \"@/*\": [\"./src/*\"] }, },\n}",
			"src/lib/pot.ts":    lib,
			"src/app.ts":        "import { brew } from '@/lib/pot'\nexport function run() { brew(1) }\n",
		}},
		{"workspace package", "web/app.ts::run", "calls", "pkg/pot/src/brew.ts::brew", map[string]string{
			"pkg/pot/package.json": `{ "name": "@cafe/pot", "exports": { "./*": { "types": "./dist/*.d.ts", "source": "./src/*.ts" } } }`,
			"pkg/pot/src/brew.ts":  lib,
			"web/app.ts":           "import { brew } from '@cafe/pot/brew'\nexport function run() { brew(1) }\n",
		}},
		{"JSX component", "app.tsx::Page", "calls", "cup.tsx::Cup", map[string]string{
			"cup.tsx": "export const Cup = ({ size }: { size: number }) => <b>{size}</b>\n",
			"app.tsx": "import { Cup } from './cup'\nexport function Page() {\n  return <div title=\"it's\">don't {true && <Cup size={1} />}</div>\n}\n",
		}},
		{"method through this and a base class", "app.ts::Bar.serve", "calls", "base.ts::Base.pour", map[string]string{
			"base.ts": "export class Base { pour() {} }\n",
			"app.ts":  "import { Base } from './base'\nexport class Bar extends Base {\n  serve = () => { this.pour() }\n}\n",
		}},
		{"receiver typed by an annotation", "app.ts::run", "calls", "bar.ts::Bar.pour", map[string]string{
			"bar.ts": "export class Bar { pour() {} }\n",
			"app.ts": "import type { Bar } from './bar'\nexport function run(bar: Bar) { bar.pour() }\n",
		}},
		{"field typed by new", "app.ts::Cafe.open", "calls", "bar.ts::Bar.pour", map[string]string{
			"bar.ts": "export class Bar { pour() {} }\n",
			"app.ts": "import { Bar } from './bar'\nexport class Cafe {\n  private bar = new Bar()\n  open() { this.bar.pour() }\n}\n",
		}},
		{"method of an object constant", "app.ts::run", "calls", "api.ts::api.fetchCup", map[string]string{
			"api.ts": "export const api = {\n  fetchCup: async (id: string): Promise<string> => id,\n}\n",
			"app.ts": "import * as remote from './api'\nexport function run() { remote.api.fetchCup('1'); }\nimport { api } from './api'\nexport function two() { api.fetchCup('2') }\n",
		}},
		{"function passed as a value", "app.ts::run", "references", "lib/pot.ts::brew", map[string]string{
			"lib/pot.ts": lib,
			"app.ts":     "import { brew } from './lib/pot'\nexport function run() { return [1, 2].map(brew) }\n",
		}},
		{"dynamic import", "app.ts::run", "calls", "lib/pot.ts::brew", map[string]string{
			"lib/pot.ts": lib,
			"app.ts":     "export async function run() {\n  const { brew } = await import('./lib/pot')\n  brew(1)\n}\n",
		}},
		{"CommonJS require", "app.js::run", "calls", "pot.js::brew", map[string]string{
			"pot.js": "function brew() {}\nmodule.exports = { brew }\n",
			"app.js": "const pot = require('./pot')\nfunction run() { pot.brew() }\n",
		}},
		{"function made by a curried wrapper", "app.ts::make.run", "calls", "lib/pot.ts::brew", map[string]string{
			"lib/pot.ts": "export const brew = Effect.fn('brew')(function* (n: number) { return n })\nexport const pour = Effect.fnUntraced(function* () {})\n",
			"app.ts":     "import { brew } from './lib/pot'\nexport const make = {\n  run: Effect.fn('run')(function* () { yield* brew(1) }),\n}\n",
		}},
		{"implementation beside a declaration file", "app.js::run", "calls", "x.js::hello", map[string]string{
			"x.js":   "export function hello() {}\n",
			"x.d.ts": "export declare function hello(): void\nexport function hello() {}\n",
			"app.js": "import { hello } from './x'\nexport function run() { hello() }\n",
		}},
		{"index file of a directory beside a file of its name", "lib/sub/app.ts::run", "calls", "lib/index.ts::brew", map[string]string{
			"lib.ts":         lib,
			"lib/index.ts":   "export function brew() {}\n",
			"lib/sub/app.ts": "import { brew } from '..'\nexport function run() { brew() }\n",
		}},
		{"member of the second object of a name", "app.ts::two", "calls", "app.ts::h.run (2)", map[string]string{
			"app.ts": "export function one() {\n  const h = { run() {} }\n  h.run()\n}\nexport function two() {\n  const h = { run() {} }\n  h.run()\n}\n",
		}},
		{"this of the second object of a name", "app.ts::h.go (2)", "calls", "app.ts::h.run (2)", map[string]string{
			"app.ts": "export function one() {\n  const h = { run() {}, go() { this.run() } }\n}\nexport function two() {\n  const h = { run() {}, go() { this.run() } }\n}\n",
		}},
		{"use at the top level of a file", "main.ts::(module)", "calls", "lib/pot.ts::brew", map[string]string{
			"lib/pot.ts": lib,
			"main.ts":    "import { brew } from './lib/pot'\nbrew(1)\n",
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			st, dir := newCrossTree(t)
			putFiles(t, dir, c.files)
			indexTree(t, st, dir)
			if got := targetsFrom(t, st, c.from, c.rel); !slices.Contains(got, c.to) {
				t.Fatalf("%s %s from %s = %v, want %s", c.rel, "targets", c.from, got, c.to)
			}
		})
	}
}

// A name in a comment, a string or JSX text, a shadowing local and an unknown
// receiver are no use of the function.
func TestScriptUsesThatAreNotEdges(t *testing.T) {
	st, dir := newCrossTree(t)
	putFiles(t, dir, map[string]string{
		"pot.ts":  "export function brew() {}\nexport function pour() {}\n",
		"app.tsx": "import { brew, pour } from './pot'\nexport function run(pour: () => void, other: any) {\n  // brew()\n  const note = 'brew()' + /brew\\(/.source\n  pour()\n  other.brew()\n  return <p title={note}>brew()</p>\n}\n",
	})
	indexTree(t, st, dir)
	if got := targetsFrom(t, st, "app.tsx::run", "calls"); len(got) != 0 {
		t.Fatalf("calls = %v, want none", got)
	}
}

// Barrels that re-export each other are walked once each, not once per path.
func TestScriptStarCycleEnds(t *testing.T) {
	files := map[string]string{"app.ts": "import { missing } from './b0'\nexport function run() { missing() }\n"}
	const barrels = 9
	for i := range barrels {
		var src strings.Builder
		for j := range barrels {
			if i != j {
				fmt.Fprintf(&src, "export * from './b%d'\n", j)
			}
		}
		files[fmt.Sprintf("b%d.ts", i)] = src.String()
	}
	st, dir := newCrossTree(t)
	putFiles(t, dir, files)
	done := make(chan struct{})
	go func() {
		defer close(done)
		indexTree(t, st, dir)
	}()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("indexing 9 barrels did not end")
	}
}

// "this" in a plain function is not the module: nothing says what it is.
func TestScriptThisOfAFunctionIsNoModuleMember(t *testing.T) {
	st, dir := newCrossTree(t)
	putFiles(t, dir, map[string]string{
		"app.ts": "export function save() {}\nexport function setup(this: any) {\n  this.save()\n}\n",
	})
	indexTree(t, st, dir)
	if got := targetsFrom(t, st, "app.ts::setup", "calls"); len(got) != 0 {
		t.Fatalf("calls = %v, want none", got)
	}
}
