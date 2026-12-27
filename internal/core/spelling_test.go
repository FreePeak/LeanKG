package core_test

import (
	"context"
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
