package core_test

import (
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/core"
)

// A row in a module's own text is listed under the variable whose declaration
// holds every line of it; a row over several keeps "(module)" and its via.
func TestCallersNameTheVariableAroundAModuleRow(t *testing.T) {
	e := indexed(t, map[string]string{
		"a.ts": "export function makers() {\n  return 1\n}\n" +
			"export function d1() {\n  return makers()\n}\n",
		"b.ts": "import { d1 } from './a'\n\nconst loaders = [\n  () => d1(),\n]\n",
		"c.ts": "import { d1 } from './a'\n\nconst one = [\n  d1(),\n]\nconst two = [\n  d1(),\n]\n",
	})
	got := compactText(t, e, core.QueryRequest{Action: "callers", Query: "makers", Args: map[string]any{"depth": 2}})
	for _, want := range []string{"b.ts:4 loaders calls d2 via d1", "c.ts:4,7 (module) calls d2 via d1"} {
		if !strings.Contains(got, want) {
			t.Errorf("answer lacks %q:\n%s", want, got)
		}
	}
}
