package core_test

import (
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/core"
)

// A list of subclasses is whole when every head that could mean the class was
// bound, however it names it.
func TestScriptHeirsComplete(t *testing.T) {
	e := indexed(t, map[string]string{
		"base.ts":   "export class Base<T> { a?: T }\nexport abstract class Deep extends Base<string> {}\n",
		"index.ts":  "export { Base as Root } from './base'\nexport * as ns from './base'\n",
		"a.ts":      "import { Root } from './index'\nexport class A extends Root<number> {}\nexport class AA extends A {}\n",
		"b.ts":      "import * as b from './base'\nimport { ns } from './index'\nexport class B extends b.Base {}\nexport class C extends ns.Deep {}\n",
		"c.ts":      "import { Base as Other } from './base'\nexport interface I extends Other<number> {}\nexport class D implements I { a?: number }\n",
		"d.d.ts":    "import { Base } from './base'\nexport declare class E extends Base<number> {}\n",
		"other.ts":  "import { Schema } from 'effect'\nexport class F extends Schema.Class<F>('F')({}) {}\nexport function use(x: Root) { return new Error() }\n",
		"deflt.ts":  "export default class Main {}\n",
		"deflt2.ts": "import Whatever from './deflt'\nexport class G extends Whatever {}\n",
		"both.ts": "export interface Job extends Record<string, string> {}\nexport const Job = build()\n" +
			"export interface Run extends Job {}\nexport const Run = build()\n" +
			"export type Again = Run\n",
	})
	for symbol, want := range map[string][]string{
		"base.ts::Base":  {"Deep ", "A ", "AA ", "B ", "C ", "I ", "D ", "E "},
		"base.ts::Deep":  {"C "},
		"a.ts::A":        {"AA "},
		"deflt.ts::Main": {"G "},
		"both.ts::Job":   {"Run "},
	} {
		text := compactText(t, e, core.QueryRequest{Action: "implementers", Query: symbol})
		for _, name := range want {
			if !strings.Contains(text, name) {
				t.Errorf("%s: no %q in\n%s", symbol, name, text)
			}
		}
		if state := lastLine(text); !strings.Contains(state, "complete") || strings.Contains(text, "possible") {
			t.Errorf("%s: want a complete list:\n%s", symbol, text)
		}
	}
}

// An alias links what names it, and is no row of its own.
func TestScriptHeirsAlias(t *testing.T) {
	e := indexed(t, map[string]string{
		"a.ts": "export interface Props { a: string }\ndeclare namespace N {\n  type Own = Props\n}\n" +
			"export type Other = Props\nexport class Holds implements Other { a = '' }\n",
	})
	text := compactText(t, e, core.QueryRequest{Action: "implementers", Query: "a.ts::Props"})
	if !strings.Contains(text, "Holds ") || strings.Contains(text, "Own ") || strings.Contains(text, "Other inherits") || !strings.Contains(lastLine(text), "complete") {
		t.Errorf("implementers of an aliased interface:\n%s", text)
	}
}

// A head that cannot be told from one of the family is a row, and the list is
// not whole.
func TestScriptHeirsOpen(t *testing.T) {
	for name, c := range map[string]struct {
		use, site string
	}{
		"mixin":            {"import { Base } from './base'\nimport { mix } from './mix'\nexport class A extends mix(Base) {}\n", "use.ts:3"},
		"class expression": {"import { Base } from './base'\nexport const A = class extends Base {}\n", "use.ts:2"},
		"inside a function": {"import { Base } from './base'\nexport function make() { return class extends Base {} }\n",
			"use.ts:2"},
		"value alias": {"import { Base } from './base'\nconst Other = Base\nexport class A extends Other {}\n", "use.ts:3"},
		"held, then computed": {"import { Base } from './base'\nimport { keep, get } from './mix'\nkeep(Base)\n" +
			"export class A extends get() {}\n", "use.ts:4"},
		"prototype": {"import { Base } from './base'\nexport function A() {}\nA.prototype = Object.create(Base.prototype)\n", "use.ts:3"},
		"parameter": {"import { Base } from './base'\nimport { keep } from './mix'\nkeep(Base)\n" +
			"export function make(Parent: any) { class A extends Parent {} return A }\n", "use.ts:4"},
	} {
		e := indexed(t, map[string]string{
			"base.ts": "export class Base {}\n",
			"mix.ts":  "export function mix(c: any) { return c }\nexport function keep(c: any) {}\nexport function get(): any { return 1 }\n",
			"use.ts":  c.use,
		})
		text := compactText(t, e, core.QueryRequest{Action: "implementers", Query: "base.ts::Base"})
		if !strings.Contains(text, c.site) || !strings.Contains(lastLine(text), "possible=") {
			t.Errorf("%s: want %s possible:\n%s", name, c.site, text)
		}
	}
}

// A computed base that spells no name is none of the family while the family
// is held nowhere.
func TestScriptHeirsComputedElsewhere(t *testing.T) {
	e := indexed(t, map[string]string{
		"base.ts": "export class Base {}\n",
		"use.ts": "import { Base } from './base'\nimport { get } from './mix'\nexport class A extends get() {}\n" +
			"export const one: Base = new Base()\nexport function is(x: unknown): x is Base { return x instanceof Base }\n",
		"mix.ts": "export function get(): any { return 1 }\n",
	})
	text := compactText(t, e, core.QueryRequest{Action: "implementers", Query: "base.ts::Base"})
	if state := lastLine(text); !strings.Contains(state, "complete") || strings.Contains(text, "possible") {
		t.Errorf("want a complete list:\n%s", text)
	}
}

func lastLine(text string) string {
	text = strings.TrimRight(text, "\n")
	return text[strings.LastIndex(text, "\n")+1:]
}

// The end line of a whole list names the walk that was made, for each shape of
// head; the rows prove that the walk is that wide.
func TestScriptHeirsSaysWhatWasWalked(t *testing.T) {
	e := indexed(t, map[string]string{
		"a.ts": "export class Base {}\nexport class Sub extends Base {}\nexport class SubSub extends Sub {}\n" +
			"export class Acts implements Base {}\nexport interface Wider extends Base {}\nexport class Last implements Wider {}\n",
		"b.ts": "export interface Port { a?: string }\nexport interface Sea extends Port {}\n" +
			"export class Dock implements Sea {}\nexport class Pier extends Dock {}\n",
		"c.ts": "export type Shape = { a?: string }\nexport interface Round extends Shape {}\nexport class Ball implements Round {}\n",
		"d.js": "export class Root {}\nexport class Leaf extends Root {}\nexport class Tip extends Leaf {}\n",
	})
	for symbol, names := range map[string][]string{
		"a.ts::Base":  {"Sub ", "SubSub ", "Acts ", "Wider ", "Last "},
		"b.ts::Port":  {"Sea ", "Dock ", "Pier "},
		"c.ts::Shape": {"Round ", "Ball "},
		"d.js::Root":  {"Leaf ", "Tip "},
	} {
		text := compactText(t, e, core.QueryRequest{Action: "implementers", Query: symbol})
		for _, name := range names {
			if !strings.Contains(text, name) {
				t.Errorf("%s: no %q in\n%s", symbol, name, text)
			}
		}
		want := "complete; index fresh; direct and indirect subclasses, implementers and sub-interfaces in indexed files, tests included"
		if state := lastLine(text); !strings.HasSuffix(state, want) {
			t.Errorf("%s: want the line to end %q:\n%s", symbol, want, text)
		}
	}
}
