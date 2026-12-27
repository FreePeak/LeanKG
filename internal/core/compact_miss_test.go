package core

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/errs"
	"github.com/FreePeak/LeanKG/internal/gitobj/gittest"
)

// compactAnswer is the compact answer of one query.
func compactAnswer(t *testing.T, e *Engine, action, query string) string {
	t.Helper()
	ans, err := e.QueryAnswer(context.Background(), QueryRequest{Action: action, Query: query, Format: FormatCompact})
	if err != nil {
		t.Fatalf("%s %q: %v", action, query, err)
	}
	return ans.Text
}

// On an index with nothing in it, "not found" says nothing about the name: the
// answer says so, and how to index.
func TestCompactMissOnAnEmptyIndex(t *testing.T) {
	e := indexedEngine(t, t.TempDir())
	for _, action := range []string{"", "exact", "callers", "callees", "impact", "context"} {
		if text := compactAnswer(t, e, action, "Widget"); !strings.Contains(text, "-- nothing is indexed, run import action=repo\n") {
			t.Errorf("%q: %q", action, text)
		}
	}
}

// A graph verb without a symbol is a missing parameter, not a name not found.
func TestGraphVerbsNeedASymbol(t *testing.T) {
	e, _ := worktreeFixture(t)
	for _, action := range []string{"callers", "callees", "impact", "context"} {
		for _, format := range []string{FormatCompact, FormatJSON} {
			for _, query := range []string{"", "  "} {
				ans, err := e.QueryAnswer(context.Background(), QueryRequest{Action: action, Query: query, Format: format})
				var refused *errs.Error
				if !errors.As(err, &refused) || refused.Entry.Code != errs.MissingParam.Code {
					t.Errorf("%s %s %q: err %v, answer %q", action, format, query, err, ans.Text)
				}
			}
		}
	}
}

// A miss says when the index may not hold the name yet: a dirty tree, or a
// commit that was not indexed.
func TestCompactMissSaysTheIndexState(t *testing.T) {
	e, dir := worktreeFixture(t)
	actions := []string{"", "exact", "callers", "callees", "impact", "context"}
	miss := func(state string) {
		t.Helper()
		for _, action := range actions {
			text := compactAnswer(t, e, action, "Widget")
			if !strings.HasPrefix(text, "-- not found: Widget") || !strings.HasSuffix(text, "; index "+state+"\n") {
				t.Errorf("%q, %s: %q", action, state, text)
			}
		}
	}
	gittest.WriteFile(t, dir, "widget.go", "package main\n\nfunc Gadget() {}\n")
	miss("dirty")
	gittest.Git(t, dir, "add", ".")
	gittest.Git(t, dir, "commit", "-m", "third")
	miss("behind, run import action=repo")
}
