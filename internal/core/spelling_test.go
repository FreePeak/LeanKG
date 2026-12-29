package core_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/core"
)

// A name no symbol spells is answered for the symbol that differs in case, and
// the answer says so and is not complete.
func TestAnotherSpellingIsSaidAndNeverComplete(t *testing.T) {
	e := indexed(t, map[string]string{
		"go.mod": "module ex\n\ngo 1.24\n",
		"a/a.go": "package a\n\nfunc Parse() {}\n\nfunc use() { Parse() }\n\ntype T struct{}\n\nfunc (T) Load() {}\n",
		"b/b.go": "package b\n\nfunc Scan() {}\n",
		"c/c.go": "package c\n\nfunc SCAN() {}\n",
	})
	for _, c := range []struct {
		action, symbol string
		args           map[string]any
		answered       string
	}{
		{"callers", "parse", nil, "a/a.go::Parse"},
		{"callees", "PARSE", nil, "a/a.go::Parse"},
		{"impact", "parse", nil, "a/a.go::Parse"},
		{"context", "parse", nil, "a/a.go::Parse"},
		{"implementers", "parse", nil, "a/a.go::Parse"},
		{"path", "use", map[string]any{"to": "parse"}, "a/a.go::Parse"},
		{"callers", "scan", nil, "b/b.go::Scan"},
	} {
		text := compactText(t, e, core.QueryRequest{Action: c.action, Query: c.symbol, Args: c.args})
		asked := c.symbol
		if to, ok := c.args["to"].(string); ok {
			asked = to
		}
		if !strings.Contains(text, "no symbol is spelled "+asked) || !strings.Contains(text, c.answered) {
			t.Errorf("%s %s does not say which symbol it answers:\n%s", c.action, asked, text)
		}
		if strings.Contains(text, "complete") {
			t.Errorf("%s %s is complete:\n%s", c.action, asked, text)
		}
	}
	// The spelling that exists, qualified or not, is said nothing about.
	for _, symbol := range []string{"Parse", "a.Parse", "a/a.go::Parse", "T.Load"} {
		if text := compactText(t, e, core.QueryRequest{Action: "callers", Query: symbol}); strings.Contains(text, "spelled") {
			t.Errorf("%s:\n%s", symbol, text)
		}
	}
	out, err := e.Query(context.Background(), core.QueryRequest{Action: "callers", Query: "parse"})
	if err != nil {
		t.Fatal(err)
	}
	if g, _ := out["guidance"].(string); !strings.Contains(g, "no symbol is spelled") {
		t.Errorf("json guidance = %q", g)
	}
}

// A name that the project declares and no element holds (an ambient type, a
// plain constant) is not answered for a symbol of another case: its place is
// said, and the other only offered.
func TestDeclaredNameIsNotAnsweredInAnotherCase(t *testing.T) {
	e := indexed(t, map[string]string{
		"web/types.ts": `declare global {
interface Store { get(): void }
type Mode = 'a' | 'b'
}
export const Limit = 10
export let Depth = 3
`,
		"web/fns.ts": `export function store() {}
export function mode() {}
export function limit() {}
export function depth() {}
export function use() { store(); mode(); limit(); depth() }
`,
	})
	declared := map[string]string{"Store": "web/types.ts:2", "Mode": "web/types.ts:3", "Limit": "web/types.ts:5",
		"Depth": "web/types.ts:6"}
	for name, at := range declared {
		want := name + " is declared at " + at + " and is not an indexed symbol, so the index holds no relations of it"
		hint := "did you mean web/fns.ts::" + strings.ToLower(name) + "?"
		for _, req := range []core.QueryRequest{
			{Action: "callers", Query: name},
			{Action: "callees", Query: name},
			{Action: "impact", Query: name},
			{Action: "context", Query: name},
			{Action: "implementers", Query: name},
			{Action: "path", Query: "use", Args: map[string]any{"to": name}},
			{Action: "path", Query: name, Args: map[string]any{"to": "use"}},
		} {
			text := compactText(t, e, req)
			if !strings.Contains(text, "not found: ") || !strings.Contains(text, want) || !strings.Contains(text, hint) ||
				strings.Contains(text, "web/fns.ts:5") || strings.Contains(text, "complete") {
				t.Errorf("%s %s:\n%s", req.Action, name, text)
			}
		}
		for _, action := range []string{"callers", "callees", "impact", "context", "explain", "implementers", "path"} {
			req := core.QueryRequest{Action: action, Query: name}
			if action == "path" {
				req = core.QueryRequest{Action: action, Query: "use", Args: map[string]any{"to": name}}
			}
			out, err := e.Query(context.Background(), req)
			if err != nil {
				t.Fatal(err)
			}
			body, err := json.Marshal(out)
			if err != nil {
				t.Fatal(err)
			}
			if g, _ := out["guidance"].(string); !strings.Contains(g, want) || strings.Contains(string(body), "web/fns.ts::use") && action != "path" ||
				!strings.Contains(string(body), `"did_you_mean":["web/fns.ts::`+strings.ToLower(name)+`"]`) {
				t.Errorf("json %s %s: %s", action, name, body)
			}
		}
	}
}

// An element of exactly the asked name is answered before a function of another
// case, whatever its kind.
func TestExactNameBeatsAnotherCase(t *testing.T) {
	e := indexed(t, map[string]string{
		"go.mod": "module ex\n\ngo 1.24\n",
		"a/a.go": "package a\n\nconst Limit = 3\n\nfunc limit() {}\n\nfunc use() int { limit(); return Limit }\n",
	})
	out, err := e.Query(context.Background(), core.QueryRequest{Action: "explain", Query: "Limit"})
	if err != nil {
		t.Fatal(err)
	}
	if g, _ := out["guidance"].(string); strings.Contains(g, "spelled") {
		t.Errorf("explain Limit: %q", g)
	}
	if text := compactText(t, e, core.QueryRequest{Action: "callers", Query: "Limit"}); strings.Contains(text, "spelled") ||
		!strings.Contains(text, "a/a.go::Limit") {
		t.Errorf("callers Limit:\n%s", text)
	}
}
