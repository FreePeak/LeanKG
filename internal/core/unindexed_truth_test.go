package core_test

import (
	"context"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/core"
)

// What the index does not hold as a symbol is not said to be missing: the file
// is indexed, or the type exists and only its member is not.
func TestMissSaysWhatExists(t *testing.T) {
	e := indexed(t, map[string]string{
		"go.mod":        "module ex\n\ngo 1.24\n",
		"a/a.go":        "package a\n\ntype T struct {\n\tName string\n}\n",
		"web/types.ts":  "// options\nexport interface Options {\n  retries: number\n}\nexport const Retries = 3\n",
		"web/limits.ts": "export const max = 3\nexport const min = 1\n",
		"web/bar.ts":    "export class Bar {\n  size = 0\n  pour() {}\n}\n",
	})
	for _, c := range []struct{ action, symbol, want string }{
		{"callers", "Options.retries", "Options is declared at web/types.ts:2; retries is not an indexed member of it"},
		{"callers", "web/types.ts::Options.retries", "Options is declared at web/types.ts:2; retries is not an indexed member of it"},
		{"impact", "Retries", "Retries is declared at web/types.ts:5 and is not an indexed symbol"},
		{"implementers", "Retries", "Retries is declared at web/types.ts:5 and is not an indexed symbol"},
		{"callers", "Bar.size", "Bar is declared at web/bar.ts:1; size is not an indexed member of it"},
		{"callers", "a.T.Name", "T is declared at a/a.go:3; Name is not an indexed member of it"},
		{"impact", "web/limits.ts", "web/limits.ts is indexed and holds no symbol"},
		{"callers", "web/limits.ts", "web/limits.ts is indexed and holds no symbol"},
		{"context", "Options.retries", "Options is declared at web/types.ts:2"},
		{"impact", "web/absent.ts", "web/absent.ts is not in the index"},
		{"callers", "Nothing.here", "-- not found: Nothing.here"},
	} {
		text := compactText(t, e, core.QueryRequest{Action: c.action, Query: c.symbol})
		if !strings.Contains(text, c.want) {
			t.Errorf("%s %s:\n%s\nwant %q", c.action, c.symbol, text, c.want)
		}
	}
	text := compactText(t, e, core.QueryRequest{Action: "path", Query: "Bar.pour", Args: map[string]any{"to": "Options.retries"}})
	if !strings.Contains(text, "Options is declared at web/types.ts:2") {
		t.Errorf("path:\n%s", text)
	}
	for _, q := range []string{"Options.retries", "web/limits.ts"} {
		out, err := e.Query(context.Background(), core.QueryRequest{Action: "callers", Query: q})
		if err != nil {
			t.Fatal(err)
		}
		if g, _ := out["guidance"].(string); !strings.Contains(g, "indexed") {
			t.Errorf("json %s guidance = %q", q, g)
		}
	}
}
