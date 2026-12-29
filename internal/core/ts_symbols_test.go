package core_test

import (
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/core"
)

var scriptShapes = map[string]string{
	"shape.ts": "export interface Shape { area(): number }\nexport interface Solid extends Shape {}\n" +
		"export type Tagged = Shape & { tag: string }\n",
	"box.ts": "import { Shape, Solid, Tagged } from './shape'\nexport class Box implements Solid { area() { return 1 } }\n" +
		"export class Cube extends Box {}\nexport class Pin implements Tagged { tag = ''; area() { return 2 } }\n" +
		"export function use(s: Shape) { return s.area() }\n",
	"loose.ts": "export const loose = { area: () => 2 }\n",
}

// The classes that say they implement an interface, directly or through another
// interface or a base class, are its implementers. TypeScript is structural, so
// a whole list says that it is one of what is declared.
func TestScriptImplementers(t *testing.T) {
	e := indexed(t, scriptShapes)
	for _, action := range []string{"implementers", "callers"} {
		text := compactText(t, e, core.QueryRequest{Action: action, Query: "shape.ts::Shape"})
		for _, want := range []string{"Box implements", "Cube implements", "Pin implements"} {
			if !strings.Contains(text, want) {
				t.Errorf("%s: no %s in\n%s", action, want, text)
			}
		}
		state := text[strings.LastIndex(strings.TrimRight(text, "\n"), "\n")+1:]
		switch {
		case action == "implementers" && (!strings.Contains(state, "complete") || !strings.Contains(text, "structural") || !strings.Contains(text, "Solid inherits_from")):
			t.Errorf("implementers do not say what they cannot know:\n%s", text)
		case action == "callers" && (!strings.Contains(state, "complete") || strings.Contains(state, "not")):
			t.Errorf("callers of the interface:\n%s", text)
		}
	}
	// A class that others extend: they are its implementations too.
	if text := compactText(t, e, core.QueryRequest{Action: "implementers", Query: "box.ts::Box"}); !strings.Contains(text, "Cube inherits_from") || strings.Contains(text, "not verified") {
		t.Errorf("implementers of a class:\n%s", text)
	}
}

// What the index cannot bind is possible only where it can be that symbol: a
// name in a type is never a function, and a call never a type.
func TestScriptOpenUsesByKind(t *testing.T) {
	e := indexed(t, map[string]string{
		"lib.ts": "export function Row() {}\nexport interface Line { a: string }\nexport const load = build(1)\n",
		"a.ts":   "import { Line } from './gone'; export function typed(x: Row) { return x }\nexport function far(x: Line, y: typeof globalThis.load) { return x }\n",
		"b.ts":   "export function run(o) { o.load(); Line() }\n",
	})
	for _, c := range []struct {
		action, symbol string
		possible       string // "" for a complete answer
	}{
		{"callers", "lib.ts::Row", ""},
		{"callers", "lib.ts::Line", "a.ts:2"},
		{"callers", "lib.ts::load", "b.ts:1"},
		{"callees", "a.ts::typed", ""},
		{"callees", "a.ts::far", ""},
		{"callees", "b.ts::run", "b.ts:1"},
	} {
		text := compactText(t, e, core.QueryRequest{Action: c.action, Query: c.symbol})
		switch {
		case c.possible == "" && (strings.Contains(text, "possible") || !strings.Contains(text, "complete")):
			t.Errorf("%s %s: want a complete answer:\n%s", c.action, c.symbol, text)
		case c.possible != "" && (!strings.Contains(text, "possible=1") || !strings.Contains(text, c.possible)):
			t.Errorf("%s %s: want %s possible:\n%s", c.action, c.symbol, c.possible, text)
		}
	}
}

// A constant that is stored in a property is not every read of that property:
// its calls are listed, and the answer says that the reads are not.
func TestScriptStoredConstant(t *testing.T) {
	e := indexed(t, map[string]string{
		"lib.ts": "export const Model = declare(1)\nexport const Request = struct({ model: Model })\n",
		"a.ts":   "export function read(r) { return r.model.name }\nexport function call(r) { return r.model() }\n",
	})
	text := compactText(t, e, core.QueryRequest{Action: "callers", Query: "lib.ts::Model"})
	for _, want := range []string{"Request references", "a.ts:2 call possible", "possible=1", "reads of it there are not listed", "not verified"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q:\n%s", want, text)
		}
	}
}

// A type or a constant named on the line of an unknown call explains nothing of
// the call.
func TestScriptNamedSymbolHidesNoCall(t *testing.T) {
	e := indexed(t, map[string]string{
		"lib.ts": "export interface Row { a: string }\nexport const Path = make(1)\nexport class Store { save() {} }\n",
		"a.ts": "import { Row, Path } from './lib'\nexport function typed(o, r: Row) { o.save() }\n" +
			"export function named(o) { o.save(Path) }\n",
	})
	for _, symbol := range []string{"a.ts::typed", "a.ts::named"} {
		if text := compactText(t, e, core.QueryRequest{Action: "callees", Query: symbol}); !strings.Contains(text, "possible=1") {
			t.Errorf("%s:\n%s", symbol, text)
		}
	}
}
