package core_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/core"
)

func constantTree(t *testing.T) *core.Engine {
	t.Helper()
	return indexed(t, map[string]string{
		"data.ts": "export function helper() {}\nexport function alpha() {}\nexport function beta() {}\n" +
			"export const HANDLERS = [alpha, beta]\nexport const ROUTES = { a: helper() }\nexport const LIMIT = 3\n",
		"use.ts": "import { ROUTES, LIMIT } from './data'\nexport function run() { return [ROUTES.a, LIMIT] }\n",
	})
}

// A literal constant as subject, target or step of a path is never a complete
// answer, in either form.
func TestLiteralConstantAnswersAreNotVerified(t *testing.T) {
	e := constantTree(t)
	for _, c := range []struct{ action, query, to string }{
		{"callees", "HANDLERS", ""}, {"callers", "LIMIT", ""},
		{"impact", "LIMIT", ""}, {"context", "LIMIT", ""}, {"explain", "LIMIT", ""},
		{"implementers", "LIMIT", ""}, {"path", "HANDLERS", "alpha"}, {"path", "run", "LIMIT"},
		{"path", "alpha", "HANDLERS"},
	} {
		req := core.QueryRequest{Action: c.action, Query: c.query}
		if c.to != "" {
			req.Args = map[string]any{"to": c.to}
		}
		label := c.action + " " + c.query + " " + c.to
		if c.action != "explain" {
			text := compactText(t, e, req)
			if strings.Contains(text, "complete") || !strings.Contains(text, "not verified") {
				t.Errorf("%s compact:\n%s", label, text)
			}
		}
		req.Format = ""
		ans, err := e.QueryAnswer(t.Context(), req)
		if err != nil {
			t.Fatalf("%s: %v", label, err)
		}
		raw, err := json.Marshal(ans.Body)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(raw), "a literal constant: ") {
			t.Errorf("%s JSON: %s", label, raw)
		}
	}
}

// A function that constants hold keeps the sites and the state it had before
// constants were symbols.
func TestConstantRowsKeepAFunctionComplete(t *testing.T) {
	e := constantTree(t)
	text := compactText(t, e, core.QueryRequest{Action: "callers", Query: "data.ts::alpha"})
	if !strings.Contains(text, "data.ts:4 HANDLERS") || !strings.Contains(text, ": 1, complete; index fresh") {
		t.Errorf("callers of alpha:\n%s", text)
	}
}

// An object constant was a symbol before literal constants were: its answers
// keep their state.
func TestObjectConstantStaysComplete(t *testing.T) {
	e := constantTree(t)
	for _, c := range []struct{ action, query string }{{"callers", "ROUTES"}, {"callees", "ROUTES"}, {"impact", "ROUTES"}} {
		text := compactText(t, e, core.QueryRequest{Action: c.action, Query: c.query})
		if !strings.Contains(text, ", complete; index fresh") || strings.Contains(text, "a literal constant: ") {
			t.Errorf("%s %s:\n%s", c.action, c.query, text)
		}
	}
}
