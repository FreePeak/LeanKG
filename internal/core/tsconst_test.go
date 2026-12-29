package core_test

import (
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/core"
)

// An exported constant that is data is a symbol: its readers are its callers.
// Not every read of a value is walked, so the answer is never complete.
func TestScriptCallersOfExportedDataConstant(t *testing.T) {
	e := indexed(t, map[string]string{
		"data.ts": "export const NAMES = ['a', 'b'] as const\nexport const LIMIT = -10\nexport const TITLE: string = 'x'\n" +
			"export const WIDE = true\nexport const KEYED = 1\nexport const PICKED = 2\nconst HIDDEN = [1]\nexport const same = HIDDEN.length\n",
		"use.ts": "import { NAMES, LIMIT, TITLE, WIDE } from './data'\n" +
			"export function has(n: string) { return NAMES.includes(n) }\nexport function cap(n: number) { return Math.min(n, LIMIT) }\n" +
			"export function head() { return TITLE }\nexport function wide() { return WIDE }\n",
		"whole.ts": "import * as X from './data'\nexport function keyed() { return X['KEYED'] }\n" +
			"export function picked() { const { PICKED } = X; return PICKED }\n",
	})
	for name, row := range map[string]string{
		"NAMES": "use.ts:2 has references", "LIMIT": "use.ts:3 cap references",
		"TITLE": "use.ts:4 head references", "WIDE": "use.ts:5 wide references",
		"KEYED": "callers of data.ts::KEYED: 0", "PICKED": "callers of data.ts::PICKED: 0",
	} {
		for _, action := range []string{"callers", "impact"} {
			text := compactText(t, e, core.QueryRequest{Action: action, Query: "data.ts::" + name})
			if action == "callers" && !strings.Contains(text, row) || !strings.Contains(text, "not verified") ||
				strings.Contains(text, "complete") || !strings.Contains(text, "a literal constant: ") {
				t.Errorf("%s %s: want %q, not verified, in\n%s", action, name, row, text)
			}
		}
	}
	// What is not exported, or is no literal, stays as it was.
	for _, name := range []string{"HIDDEN", "same"} {
		if text := compactText(t, e, core.QueryRequest{Action: "callers", Query: "data.ts::" + name}); !strings.Contains(text, "not an indexed symbol") {
			t.Errorf("%s is indexed:\n%s", name, text)
		}
	}
}
