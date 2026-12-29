package core_test

import (
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/core"
)

// Every question the agent is taught has an action that answers it as written.
func TestEveryTaughtQuestionIsAnswered(t *testing.T) {
	e := indexed(t, map[string]string{
		"go.mod": "module ex\n\ngo 1.24\n",
		"a/a.go": "package a\n\ntype Store interface{ Put() }\n\ntype Disk struct{}\n\nfunc (Disk) Put() {}\n\nfunc Save(s Store) { s.Put() }\n\nfunc Run() { Save(Disk{}) }\n\nfunc Start() { Run() }\n",
	})
	asks := map[string]core.QueryRequest{
		"":             {Query: "Save"},
		"callers":      {Query: "Save"},
		"implementers": {Query: "Store"},
		"callees":      {Query: "Run"},
		"impact":       {Query: "a/a.go::Save"},
		"path":         {Query: "Run", Args: map[string]any{"to": "Save"}},
	}
	deep := 0
	for _, q := range core.Questions {
		req, ok := asks[q.Action]
		if !ok {
			t.Fatalf("no call to try for %q (%q)", q.Ask, q.Action)
		}
		req.Action = q.Action
		if q.Depth > 0 {
			// The second level is in the answer, and each surface is told how.
			deep++
			req.Args = map[string]any{"depth": q.Depth}
			if text := compactText(t, e, req); !strings.Contains(text, " d2") {
				t.Errorf("%s: no second level:\n%s", q.Ask, text)
			}
			if want := "callers=who calls X, +args.depth:2=" + q.Ask; !strings.Contains(core.QuestionTable(), want) {
				t.Errorf("no %q in %s", want, core.QuestionTable())
			}
		}
		if text := compactText(t, e, req); strings.Contains(text, "not found") || !strings.Contains(text, "a/a.go:") {
			t.Errorf("%s:\n%s", q.Ask, text)
		}
	}
	if len(core.Questions) != len(asks)+deep || deep != 1 {
		t.Errorf("%d questions, %d of them with a depth, %d calls tried", len(core.Questions), deep, len(asks))
	}
}
