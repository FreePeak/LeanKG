package core_test

import (
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/core"
)

// A possible row names the declaration its line is in, as a certain row does.
func TestPossibleRowNamesItsDeclaration(t *testing.T) {
	e := indexed(t, map[string]string{
		"engine.ts": "export class Engine { run() {} }\n",
		"use.ts": "export class Car {\n  drive(x: any) {\n    x.run()\n  }\n}\n" +
			"export function outer() {\n  function inner(y: any) {\n    y.run()\n  }\n  return inner\n}\n" +
			"declare const z: any\nz.run()\n",
	})
	text := compactText(t, e, core.QueryRequest{Action: "callers", Query: "engine.ts::Engine.run"})
	for _, want := range []string{
		"use.ts:3 Car.drive possible | x.run()",
		":8 outer > inner possible | y.run()",
		":13 possible | z.run()",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in\n%s", want, text)
		}
	}
}
