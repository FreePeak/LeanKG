package index

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

const tsShapes = "export interface Shape { area(): number }\nexport interface Solid extends Shape { volume(): number }\n"

func TestScriptInterfaces(t *testing.T) {
	checkEdges(t, []edgeCase{
		{"class implements an interface", "a.ts::Box", "implements", "shape.ts::Shape", map[string]string{
			"shape.ts": tsShapes,
			"a.ts":     "import type { Shape } from './shape'\nexport class Box implements Shape { area() { return 1 } }\n",
		}},
		{"the class that implements uses the interface", "a.ts::Box", "references", "shape.ts::Shape", map[string]string{
			"shape.ts": tsShapes,
			"a.ts":     "import { Shape } from './shape'\nexport class Box implements Shape { area() { return 1 } }\n",
		}},
		{"a list of interfaces with type arguments", "a.ts::Box", "implements", "shape.ts::Solid", map[string]string{
			"shape.ts": tsShapes,
			"a.ts":     "import { Shape, Solid } from './shape'\ninterface Held<T> { held: T }\nexport class Box implements Held<Shape>, Solid { held!: Shape }\n",
		}},
		{"interface extends interface", "shape.ts::Solid", "inherits_from", "shape.ts::Shape", map[string]string{
			"shape.ts": tsShapes,
		}},
		{"class extends class", "a.ts::Cube", "inherits_from", "b.ts::Box", map[string]string{
			"b.ts": "export class Box {}\n",
			"a.ts": "import { Box } from './b'\nexport class Cube extends Box {}\n",
		}},
		{"through a namespace import and a barrel", "a.ts::Box", "implements", "shape.ts::Shape", map[string]string{
			"shape.ts": tsShapes,
			"index.ts": "export * from './shape'\n",
			"a.ts":     "import * as shapes from './index'\nexport class Box implements shapes.Shape {}\n",
		}},
		{"type re-export", "a.ts::Box", "implements", "shape.ts::Shape", map[string]string{
			"shape.ts": tsShapes,
			"index.ts": "export type { Shape as Outline } from './shape'\n",
			"a.ts":     "import type { Outline } from './index'\nexport class Box implements Outline {}\n",
		}},
		{"annotation", "a.ts::draw", "references", "shape.ts::Shape", map[string]string{
			"shape.ts": tsShapes,
			"a.ts":     "import { Shape } from './shape'\nexport function draw(s: Shape) {}\n",
		}},
		{"interface member", "a.ts::Scene", "references", "shape.ts::Shape", map[string]string{
			"shape.ts": tsShapes,
			"a.ts":     "import { Shape } from './shape'\nexport interface Scene { parts: Shape[]; add(part: Shape): void }\n",
		}},
	})
}

// Two declarations of one interface are one symbol, a class takes the interface
// of its name, and a type beside a value of its name is a second symbol.
func TestScriptSymbolNames(t *testing.T) {
	st, dir := newCrossTree(t)
	putFiles(t, dir, map[string]string{
		"a.ts": "export interface Opt { a: string }\nexport interface Opt { b: Base }\nexport interface Base {}\n" +
			"export interface Card extends Base {}\nexport class Card {}\n" +
			"export interface Tool {}\nexport function Tool() {}\n" +
			"export function local() { interface Hidden {}; const h: Hidden = {}; return h }\n",
	})
	indexTree(t, st, dir)
	for _, qn := range []string{"a.ts::Opt", "a.ts::Card", "a.ts::Tool", "a.ts::Tool (2)", "a.ts::Base"} {
		mustFind(t, st, qn)
	}
	for _, qn := range []string{"a.ts::Opt (2)", "a.ts::Card (2)", "a.ts::Hidden"} {
		if els, err := st.FindExact(t.Context(), qn); err != nil || len(els) != 0 {
			t.Fatalf("%s: %d elements, %v", qn, len(els), err)
		}
	}
	if got := targetsFrom(t, st, "a.ts::Opt", "references"); !slices.Contains(got, "a.ts::Base") {
		t.Fatalf("the second declaration of Opt: %v", got)
	}
	if got := targetsFrom(t, st, "a.ts::Card", "implements"); !slices.Contains(got, "a.ts::Base") {
		t.Fatalf("the interface merged into Card: %v", got)
	}
	if el := mustFind(t, st, "a.ts::Tool"); el.ElementType != "function" {
		t.Fatalf("Tool is a %s", el.ElementType)
	}
	if el := mustFind(t, st, "a.ts::Tool (2)"); el.ElementType != "type" {
		t.Fatalf("Tool (2) is a %s", el.ElementType)
	}
}

const tsModels = "export type ID = string\nexport type Row = { id: ID }\nexport function schema() {}\n" +
	"export type User = Row\nexport enum Color { Red }\n"

// A use of a type, wherever a type is written, is a use of its symbol.
func TestScriptTypeUses(t *testing.T) {
	use := func(name, body, to string) edgeCase {
		return edgeCase{name, "a.ts::f", "references", to, map[string]string{
			"m.ts": tsModels,
			"a.ts": "import { ID, Row, User, Color, schema } from './m'\n" + body,
		}}
	}
	checkEdges(t, []edgeCase{
		use("parameter", "export function f(x: ID) {}\n", "m.ts::ID"),
		use("return type", "export function f(): Row[] { return [] }\n", "m.ts::Row"),
		use("generic argument", "export function f() { return new Map<string, Row>() }\n", "m.ts::Row"),
		use("call type argument", "export function f() { return get<Row>() }\n", "m.ts::Row"),
		use("type parameter bound", "export function f<T extends Row>(t: T) {}\n", "m.ts::Row"),
		use("satisfies", "export function f() { return {} satisfies Row }\n", "m.ts::Row"),
		use("as", "export function f(x) { return x as Row }\n", "m.ts::Row"),
		use("keyof", "export function f(k: keyof Row) {}\n", "m.ts::Row"),
		use("typeof", "export function f(k: typeof schema) {}\n", "m.ts::schema"),
		use("conditional", "export function f<T>(x: T extends ID ? Row : never) {}\n", "m.ts::Row"),
		use("object type member", "export function f(x: { rows?: Array<Row>; get(id: ID): void }) {}\n", "m.ts::ID"),
		use("function type", "export function f(cb: (r: Row) => void) {}\n", "m.ts::Row"),
		use("tuple", "export function f(x: [first: Row, ID?]) {}\n", "m.ts::Row"),
		use("template type", "export function f(x: `id-${ID}`) {}\n", "m.ts::ID"),
		use("an arrow's return", "export const f = (): Row => ({ id: '' })\n", "m.ts::Row"),
		use("an enum type", "export function f(c: Color) {}\n", "m.ts::Color"),
		use("an enum member", "export function f() { return Color.Red }\n", "m.ts::Color"),
		use("an enum member as a type", "export function f(c: Color.Red) {}\n", "m.ts::Color"),
		{"import type query", "a.ts::f", "references", "m.ts::Row", map[string]string{
			"m.ts": tsModels, "a.ts": "export function f(r: import('./m').Row) {}\n",
		}},
		{"an alias of an alias", "m.ts::User", "references", "m.ts::Row", map[string]string{"m.ts": tsModels}},
		{"export default interface", "a.ts::f", "references", "m.ts::Opts", map[string]string{
			"m.ts": "export default interface Opts { a: string }\n", "a.ts": "import Opts from './m'\nexport function f(o: Opts) {}\n",
		}},
		{"a method of a class", "a.ts::C.m", "references", "m.ts::Row", map[string]string{
			"m.ts": tsModels, "a.ts": "import { Row } from './m'\nexport class C { m(r?: Row) {} }\n",
		}},
		{"a class field", "a.ts::C", "references", "m.ts::Row", map[string]string{
			"m.ts": tsModels, "a.ts": "import { Row } from './m'\nexport class C { private rows: Row[] = [] }\n",
		}},
	})
}

// A name in a type that is a type parameter, a local type or a member's key is
// no use of the symbol of that name, and a function is no type.
func TestScriptTypeShadows(t *testing.T) {
	st, dir := newCrossTree(t)
	putFiles(t, dir, map[string]string{
		"m.ts": "export interface Row { id: string }\nexport function save() {}\n",
		"a.ts": "import { Row, save } from './m'\n" +
			"export function a<Row>(x: Row) {}\n" +
			"export function b() { type Row = number; const x: Row = 1; return x }\n" +
			"export function c(x: { Row: string; save(): void }) {}\n" +
			"export function d(x: save) {}\n" +
			"export class E<Row> { m(x: Row) {} }\n" +
			"export type F = { [Row in string]: Row }\n",
	})
	indexTree(t, st, dir)
	for _, from := range []string{"a.ts::a", "a.ts::b", "a.ts::c", "a.ts::d", "a.ts::E", "a.ts::E.m", "a.ts::F"} {
		if got := targetsFrom(t, st, from, "references"); len(got) != 0 {
			t.Errorf("%s: %v", from, got)
		}
	}
}

// An enum is a symbol of its file.
func TestScriptEnums(t *testing.T) {
	st, dir := newCrossTree(t)
	putFiles(t, dir, map[string]string{"m.ts": tsModels + "export const enum Flag { On }\n"})
	indexTree(t, st, dir)
	for _, qn := range []string{"m.ts::Color", "m.ts::Flag", "m.ts::User", "m.ts::schema"} {
		mustFind(t, st, qn)
	}
}

// An incremental run over edits, renames and deletes of types and of their users
// holds what a first index does.
func TestScriptTypesStayFresh(t *testing.T) {
	dir := t.TempDir()
	put := func(files map[string]string) { putFiles(t, dir, files) }
	remove := func(name string) {
		if err := os.Remove(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	put(map[string]string{
		"m.ts":     "export interface Row { id: string }\nexport type ID = string\nexport enum Color { Red }\n",
		"index.ts": "export * from './m'\n",
		"a.ts": "import { Row, ID, Color } from './index'\nexport class A implements Row { id: ID = '' }\n" +
			"export interface Wide extends Row {}\nexport function f(c: Color) {}\n",
	})
	check := freshParity(t, dir)
	check("first")
	for _, step := range []struct {
		name  string
		files map[string]string
		gone  string
	}{
		{"a type is renamed", map[string]string{"m.ts": "export interface Line { id: string }\nexport type ID = string\nexport enum Color { Red }\n"}, ""},
		{"and renamed back under an export", map[string]string{"m.ts": "interface Line { id: string }\nexport type ID = string\nexport enum Color { Red }\nexport type { Line as Row }\n"}, ""},
		{"an interface becomes a type alias", map[string]string{"m.ts": "export type Row = { id: string }\nexport const ID = 1\nexport enum Color { Red }\n"}, ""},
		{"a type becomes a class", map[string]string{"m.ts": "export class Row { id = '' }\nexport type ID = string\nexport enum Color { Red }\n"}, ""},
		{"a user changes", map[string]string{"a.ts": "import { Row } from './index'\nexport class A {}\nexport function f(r: Row) {}\n"}, ""},
		{"the barrel names another module", map[string]string{"index.ts": "export * from './n'\n", "n.ts": "export interface Row { n: number }\n"}, ""},
		{"the declaring file is deleted", nil, "n.ts"},
		{"it comes back", map[string]string{"n.ts": "export interface Row { n: number }\n"}, ""},
		{"a user is deleted", nil, "a.ts"},
	} {
		put(step.files)
		if step.gone != "" {
			remove(step.gone)
		}
		check(step.name)
	}
}
