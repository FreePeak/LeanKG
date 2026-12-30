package core_test

import (
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/core"
)

// A name that hides the imported constant is no certain use of it.
func TestScriptHiddenConstantIsNoUse(t *testing.T) {
	for label, use := range map[string]string{
		"block let":    "export function f() {\n  {\n    const NAMES = 'x'\n    return NAMES\n  }\n}\n",
		"parameter":    "export function f(NAMES: string) {\n  return NAMES\n}\n",
		"arrow":        "export const f = (NAMES: string) =>\n  NAMES\n",
		"destructured": "export function f(o: any) {\n  const { NAMES } = o\n  return NAMES\n}\n",
		"renamed":      "export function f(o: any) {\n  const { a: NAMES } = o\n  return NAMES\n}\n",
		"array bound":  "export function f(o: any) {\n  const [NAMES] = o\n  return NAMES\n}\n",
		"in pattern":   "export function f({ NAMES }: any) {\n  return NAMES\n}\n",
		"catch":        "export function f() {\n  try { f() } catch (NAMES) {\n    return NAMES\n  }\n}\n",
		"for of":       "export function f(o: any) {\n  for (const NAMES of o) {\n    return NAMES\n  }\n}\n",
	} {
		e := indexed(t, map[string]string{
			"data.ts": "export const NAMES = ['a', 'b']\n",
			"use.ts":  "import { NAMES } from './data'\n" + use,
		})
		text := compactText(t, e, core.QueryRequest{Action: "callers", Query: "data.ts::NAMES"})
		for _, row := range strings.Split(text, "\n") {
			// The import itself is line 1.
			if strings.HasPrefix(row, "use.ts:") && !strings.HasPrefix(row, "use.ts:1 ") && !strings.Contains(row, "possible") {
				t.Errorf("%s: certain use of a hidden name:\n%s", label, text)
			}
		}
	}
}
