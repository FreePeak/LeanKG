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
		"a/a.go": "package a\n\ntype Store interface{ Put() }\n\ntype Disk struct{}\n\nfunc (Disk) Put() {}\n\nfunc Save(s Store) { s.Put() }\n\nfunc Run() { Save(Disk{}) }\n",
	})
	asks := map[string]core.QueryRequest{
		"":             {Query: "Save"},
		"callers":      {Query: "Save"},
		"implementers": {Query: "Store"},
		"callees":      {Query: "Run"},
		"impact":       {Query: "a/a.go::Save"},
		"path":         {Query: "Run", Args: map[string]any{"to": "Save"}},
	}
	for _, q := range core.Questions {
		req, ok := asks[q.Action]
		if !ok {
			t.Fatalf("no call to try for %q (%q)", q.Ask, q.Action)
		}
		req.Action = q.Action
		if text := compactText(t, e, req); strings.Contains(text, "not found") || !strings.Contains(text, "a/a.go:") {
			t.Errorf("%s:\n%s", q.Ask, text)
		}
	}
	if len(core.Questions) != len(asks) {
		t.Errorf("%d questions, %d calls tried", len(core.Questions), len(asks))
	}
}
