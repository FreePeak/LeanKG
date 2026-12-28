package core_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/core"
)

// nested is a target called from functions declared inside other functions.
var nested = map[string]string{
	"src/a.ts": `export function target() {}
export function make() {
  const save = () => { target(); };
  function load() { target(); }
  return { save, load };
}
export class Box {
  run() {
    const go = () => target();
    go();
  }
}
export function top() { target(); }
`,
}

// A caller declared inside a function is named after the outermost one too.
func TestNestedCallerNamesTheOuterDeclaration(t *testing.T) {
	e := indexed(t, nested)
	for _, action := range []string{"callers", "impact"} {
		text := compactText(t, e, core.QueryRequest{Action: action, Query: "target"})
		for _, want := range []string{" make > save", " make > load", " Box.run > go", ":13 top"} {
			if strings.Count(text, want) != 1 {
				t.Errorf("%s: want one row with %q:\n%s", action, want, text)
			}
		}
		if strings.Contains(text, "> top") || strings.Contains(text, "> Box.run >") {
			t.Errorf("%s: a top level caller or a method is wrapped:\n%s", action, text)
		}
		ans, err := e.QueryAnswer(t.Context(), core.QueryRequest{Action: action, Query: "target"})
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(ans.Body)
		for _, want := range []string{`"enclosing":{`, `"src/a.ts::save":"make"`, `"src/a.ts::go":"Box.run"`} {
			if !strings.Contains(string(raw), want) {
				t.Errorf("%s json: no %s:\n%s", action, want, raw)
			}
		}
	}
}
