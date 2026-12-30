package core_test

import (
	"context"
	"encoding/json"
	"fmt"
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
	// A limit that cuts the row's lines leaves its name.
	got = compactText(t, e, core.QueryRequest{Action: "callers", Query: "d1", Limit: 2})
	if want := "c.ts:4 (module) calls"; !strings.Contains(got, want) {
		t.Errorf("cut answer lacks %q:\n%s", want, got)
	}
}

// A row no element's text holds gets its line from the file, in text and JSON,
// and a size limit takes those lines back before it takes a row.
func TestCallersShowTheLineOfAModuleRow(t *testing.T) {
	files := map[string]string{"a.ts": "export function makers() {\n  return 1\n}\n" +
		"export function d1() {\n  return makers()\n}\n"}
	for i := range 12 {
		files[fmt.Sprintf("m%02d.ts", i)] = "import { d1 } from './a'\n\nconst loaders = [\n  () => d1(), // " +
			strings.Repeat("x", 200) + "\n]\n"
	}
	e := indexed(t, files)
	ask := core.QueryRequest{Action: "callers", Query: "makers", Args: map[string]any{"depth": 2}}
	full := compactText(t, e, ask)
	if want := "m11.ts:4 loaders calls d2 via d1 | () => d1(), // " + strings.Repeat("x", 85) + "...\n"; !strings.Contains(full, want) {
		t.Fatalf("answer lacks %q:\n%s", want, full)
	}
	ask.Args["token_budget"] = 250
	cut := compactText(t, e, ask)
	if strings.Count(cut, ".ts:4 ") != 12 || !strings.Contains(cut, ", complete;") || !strings.Contains(cut, "m00.ts:4 loaders calls d2 via d1 |") {
		t.Errorf("a budget that holds the rows bare lost one, or every line:\n%s", cut)
	}
	ask.Format, ask.Args = core.FormatJSON, map[string]any{"depth": 2}
	ans, err := e.QueryAnswer(context.Background(), ask)
	if err != nil {
		t.Fatal(err)
	}
	if raw, _ := json.Marshal(ans.Raw); !strings.Contains(string(raw), "m11.ts::(module) d2 | () =\\u003e d1()") {
		t.Errorf("JSON lacks the line: %s", raw)
	}
}
