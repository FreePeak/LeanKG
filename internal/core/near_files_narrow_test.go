package core_test

import (
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/core"
)

// Each file not read either cannot name the symbol, and the answer is complete,
// or could, and is listed with its line.
func TestUnreadFilesThatCannotNameTheSymbol(t *testing.T) {
	const brew = "export function brew() {}\n"
	const user = "// brew: a word of the file, read first as the nearest\nexport const u = 1\n"
	for name, c := range map[string]struct {
		pot, far, ask string
		listed        bool
	}{
		"comment and string":    {"export class Pot {\n  brew() {}\n}\n", "// x.brew()\nexport const s = 'x.brew()'\n", "lib/pot.ts::Pot.brew", false},
		"computed member":       {"export class Pot {\n  brew() {}\n}\n", "export function f(x: any) {\n  x['brew']()\n}\n", "lib/pot.ts::Pot.brew", true},
		"no import path":        {brew, "export function f(x: any) {\n  x.brew()\n}\n", "lib/pot.ts::brew", false},
		"import path":           {brew, "import * as p from '../lib/pot'\nexport function f() {\n  p.brew()\n}\n", "lib/pot.ts::brew", false},
		"passed on as a value":  {brew + "export const api = { brew }\n", "export function f(x: any) {\n  x.brew()\n}\n", "lib/pot.ts::brew", true},
		"a method needs none":   {"export class Pot {\n  brew() {}\n}\n", "export function f(x: any) {\n  x.brew()\n}\n", "lib/pot.ts::Pot.brew", true},
		"not exported":          {"function brew() {}\nbrew()\nexport const other = 1\n", "import { other } from '../lib/pot'\nexport function f(x: any) {\n  x.brew(other)\n}\n", "lib/pot.ts::brew", false},
		"a type without import": {"export interface brew {}\n", "export function f(x: any) {\n  return x.brew\n}\n", "lib/pot.ts::brew", false},
	} {
		t.Run(name, func(t *testing.T) {
			e := indexed(t, map[string]string{"lib/pot.ts": c.pot, "lib/user.ts": user, "zz/far.ts": c.far})
			core.NearFiles(e, 1)
			got := askCallers(t, e, c.ask, "")
			if name == "import path" {
				if !strings.Contains(got, "zz/far.ts:3") {
					t.Fatalf("an importer is listed with its line:\n%s", got)
				}
				return
			}
			if listed := strings.Contains(got, "zz/far.ts:"); listed != c.listed || strings.Contains(got, "not read") {
				t.Fatalf("listed=%v, want %v:\n%s", listed, c.listed, got)
			}
			if !c.listed && !strings.Contains(got, ", complete;") {
				t.Fatalf("want complete:\n%s", got)
			}
		})
	}
}
