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
// the list never reads as whole; who uses the name does.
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
		case action == "implementers" && (!strings.Contains(state, "not verified") || !strings.Contains(text, "structural")):
			t.Errorf("implementers do not say what they cannot know:\n%s", text)
		case action == "callers" && (!strings.Contains(state, "complete") || strings.Contains(state, "not")):
			t.Errorf("callers of the interface:\n%s", text)
		}
	}
	// A class that others extend: they are its implementations too.
	if text := compactText(t, e, core.QueryRequest{Action: "implementers", Query: "box.ts::Box"}); !strings.Contains(text, "Cube inherits_from") || !strings.Contains(text, "not verified") {
		t.Errorf("implementers of a class:\n%s", text)
	}
}
