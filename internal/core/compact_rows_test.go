package core_test

import (
	"regexp"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/core"
)

// An impact row leaves out the path the row before it has, the relation calls
// and depth 1; the other verbs keep the whole row.
func TestCompactImpactRowsAreShort(t *testing.T) {
	e := indexed(t, map[string]string{
		"go.mod": "module ex\n\ngo 1.24\n",
		"a/s.go": "package a\n\ntype Sink interface {\n\tPut(v int)\n}\n",
		"a/m.go": "package a\n\ntype Mem struct{}\n\nfunc (Mem) Put(v int) {}\n\nfunc Drain(s Sink) { s.Put(1) }\n\nfunc Again(s Sink) { s.Put(2) }\n\nfunc Top() { Drain(Mem{}) }\n",
		"a/z.go": "package a\n\ntype Disk struct{}\n\nfunc (Disk) Put(v int) {}\n",
	})
	text := compactText(t, e, core.QueryRequest{Action: "impact", Query: "a/s.go::Sink"})
	// Rows of one path are adjacent within a depth, so each path is said once.
	said := map[string]int{}
	for _, m := range regexp.MustCompile(`(?m)^([^:\s-]+):\d+ \S+(?: \S+)?$`).FindAllStringSubmatch(text, -1) {
		said[m[1]]++
	}
	if said["a/m.go"] != 1 || !strings.Contains(text, "\n:") || strings.Contains(text, " calls") || strings.Contains(text, " d1") {
		t.Errorf("impact:\n%s", text)
	}
	// The answer explains its short rows, and only an answer that has them.
	legend := "\":n\" = file above"
	if !strings.Contains(text, legend) {
		t.Errorf("impact does not explain a short row:\n%s", text)
	}
	if text := compactText(t, e, core.QueryRequest{Action: "impact", Query: "a/m.go::Drain"}); strings.Contains(text, "\n:") || strings.Contains(text, legend) {
		t.Errorf("impact without a short row:\n%s", text)
	}
	text = compactText(t, e, core.QueryRequest{Action: "callers", Query: "a/m.go::Drain"})
	if !strings.Contains(text, "a/m.go:11 Top calls d1 | ") {
		t.Errorf("callers:\n%s", text)
	}
	// Cut by the limit or by the budget, the first row still names its file.
	for _, req := range []core.QueryRequest{
		{Action: "impact", Query: "a/s.go::Sink", Limit: 2},
		{Action: "impact", Query: "a/s.go::Sink", Args: map[string]any{"token_budget": 25}},
	} {
		if text := compactText(t, e, req); strings.HasPrefix(text, ":") || !strings.Contains(text, "cut to ") {
			t.Errorf("cut %d %v:\n%s", req.Limit, req.Args, text)
		}
	}
}

// A callee row names where the callee is declared and the lines of the calls.
func TestCompactCalleesGiveTheCallLines(t *testing.T) {
	e := indexed(t, map[string]string{
		"go.mod": "module ex\n\ngo 1.24\n",
		"a/a.go": "package a\n\nfunc One() {}\n\nfunc Two() {}\n\nfunc Use() {\n\tOne()\n\tTwo()\n\tOne()\n}\n",
	})
	want := "a/a.go:3 One calls d1 @8,10\na/a.go:5 Two calls d1 @9\n" +
		"-- callees of a/a.go::Use: 2, complete; index fresh\n"
	if text := compactText(t, e, core.QueryRequest{Action: "callees", Query: "a/a.go::Use"}); text != want {
		t.Errorf("callees:\n%s", text)
	}
}
