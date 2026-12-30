package core

import (
	"context"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/gitobj/gittest"
)

// Lines stand under a row only while the whole element is where the index says.
func TestNoExtraLinesOfAnElementThatIsNotAsIndexed(t *testing.T) {
	const gosrc = "package main\n\nfunc AlphaBill() {\n\thelper()\n\ttotal := computeInvoiceTax()\n\t_ = total\n}\n\n" +
		"func helper() {}\n\nfunc computeInvoiceTax() int { return 0 }\n"
	for _, c := range []struct{ name, file, src, edited, query string }{
		{"longer names", "a.go", gosrc, strings.NewReplacer("\thelper()", "\thelperAll()",
			"total := computeInvoiceTax()", "total := computeInvoiceTaxLater()").Replace(gosrc), "AlphaBill"},
		{"names in a comment", "a.go", gosrc, strings.Replace(gosrc, "\thelper()", "\t// helper() is gone", 1), "AlphaBill"},
		{"another function at the line", "a.go", gosrc, strings.Replace(gosrc, "func AlphaBill", "func Gamma", 1) +
			"\nfunc AlphaBill() {}\n", "AlphaBill computeInvoiceTax total"},
		{"longer last line", "a.py", "def settle_book():\n    return walrus\n", "def settle_book():\n    return walrus + 1\n",
			"settle_book walrus"},
	} {
		dir := t.TempDir()
		gittest.WriteFile(t, dir, c.file, c.src)
		e := indexedEngine(t, dir)
		ask := func() string {
			got, _, err := e.Compact(context.Background(), QueryRequest{Query: c.query, Style: CompactStyle{CLI: true}})
			if err != nil {
				t.Fatal(err)
			}
			return got
		}
		if got := ask(); !strings.Contains(got, "\n  ") {
			t.Fatalf("%s: an unchanged file has lines:\n%s", c.name, got)
		}
		gittest.WriteFile(t, dir, c.file, c.edited)
		first, rest, _ := strings.Cut(ask(), "\n")
		if strings.HasPrefix(rest, "  ") {
			t.Errorf("%s: lines under %q:\n%s", c.name, first, rest)
		}
	}
}

// An include has no body: what follows it in the file is not its line.
func TestNoBodyLineOfAnImport(t *testing.T) {
	dir := t.TempDir()
	gittest.WriteFile(t, dir, "l.c", "#include <stdio.h>\n\n/*\n * quantum rebate here\n */\nstatic int\nrebate(void)\n{\n\treturn 1;\n}\n")
	e := indexedEngine(t, dir)
	got, _, err := e.Compact(context.Background(), QueryRequest{Query: "stdio quantum", Style: CompactStyle{CLI: true}})
	if err != nil {
		t.Fatal(err)
	}
	_, after, found := strings.Cut(got, "l.c:1 stdio.h")
	if _, under, _ := strings.Cut(after, "\n"); !found || strings.HasPrefix(under, "  :") {
		t.Errorf("want an include row with no line under it:\n%s", got)
	}
}

// Of a body over the content bound, only the calls in the stored part are said:
// nothing checks the rest.
func TestCallsOfAClippedElementStopAtItsStoredPart(t *testing.T) {
	dir := t.TempDir()
	gittest.WriteFile(t, dir, "a.go", "package main\n\nfunc AlphaBill() {\n\thelper()\n"+
		strings.Repeat("\t// pad pad pad pad pad pad pad pad pad\n", 250)+
		"\tcomputeInvoiceTax()\n}\n\nfunc helper() {}\n\nfunc computeInvoiceTax() {}\n")
	e := indexedEngine(t, dir)
	got, _, err := e.Compact(context.Background(), QueryRequest{Query: "AlphaBill", Style: CompactStyle{CLI: true}})
	if err != nil || !strings.Contains(got, "\n  calls: helper\n") {
		t.Errorf("%v\n%s", err, got)
	}
}
