package core_test

import (
	"context"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/core"
)

var searchLinesRepo = map[string]string{
	"go.mod": "module ex\n\ngo 1.24\n",
	"a/a.go": `package a

// Load reads settings.
func Load(path string) error {
	n := len(path) // ledger
	_ = n
	return guard(path) // the ledgerOverdraft limit
}

func guard(p string) error { return nil }
`,
}

// The first row, a function, names what it calls here, in source order.
func TestSearchNamesWhatTheFirstHitCalls(t *testing.T) {
	src := "package a\n\nimport \"fmt\"\n\nfunc Run() {\n\tfmt.Println()\n"
	defs := ""
	for _, name := range []string{"j", "i", "h", "g", "f", "e", "d", "c", "b", "a"} {
		src, defs = src+"\t"+name+"1()\n", defs+"\nfunc "+name+"1() {}\n"
	}
	e := indexed(t, map[string]string{"go.mod": "module ex\n\ngo 1.24\n", "a/a.go": src + "}\n" + defs})
	const want = "\n  calls: j1, i1, h1, g1, f1, e1, d1, c1 +2 more\n"
	if got := compactText(t, e, core.QueryRequest{Query: "Run"}); !strings.Contains(got, want) {
		t.Errorf("got\n%s\nwant the line %q", got, want)
	}
	if got := compactText(t, e, core.QueryRequest{Query: "a1"}); strings.Contains(got, "calls:") {
		t.Errorf("a1 calls nothing, yet:\n%s", got)
	}
}

// A row that lacks a query word its body holds is followed by the body line that
// holds most of the words, at its real line number.
func TestSearchAddsTheBodyLineTheRowLacks(t *testing.T) {
	e := indexed(t, searchLinesRepo)
	const want = "a/a.go:4 Load | func Load(path string) error {\n  :7 | return guard(path) // the ledgerOverdraft limit\n"
	for _, style := range []core.CompactStyle{{CLI: true}, {CLI: true, SnippetOnly: true}} {
		got, _, err := e.Compact(context.Background(), core.QueryRequest{Query: "Load ledger overdraft", Style: style})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(got, want) {
			t.Errorf("snippet only %v:\n%s\nwant it to start\n%s", style.SnippetOnly, got, want)
		}
	}
	if got := compactText(t, e, core.QueryRequest{Query: "Load path"}); strings.Contains(got, "\n  :") {
		t.Errorf("the signature holds every word, yet:\n%s", got)
	}
}
