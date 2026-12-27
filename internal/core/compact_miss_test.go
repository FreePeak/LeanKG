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

// An ambiguous name is an answer too: it ends with a state line, and says when
// the list of symbols is not all of them.
func TestCompactAmbiguousAnswerHasAStateLine(t *testing.T) {
	e, dir := worktreeFixture(t)
	src := "package main\n"
	for _, typ := range []string{"A", "B", "C", "D"} {
		src += "\ntype " + typ + " struct{}\n\nfunc (" + typ + ") Run() {}\n"
	}
	gittest.WriteFile(t, dir, "run.go", src)
	gittest.Git(t, dir, "add", ".")
	gittest.Git(t, dir, "commit", "-m", "runners")
	e = indexedEngine(t, dir)
	e.worktree.ttl = 0
	for _, state := range []string{"fresh", "dirty"} {
		text := compactAnswer(t, e, "callers", "Run")
		if !strings.HasPrefix(text, "ambiguous: 4 symbols match Run; pass one as query:\n") ||
			!strings.HasSuffix(text, "\n-- callers of Run: not verified; index "+state+"\n") {
			t.Errorf("%s: %q", state, text)
		}
		gittest.WriteFile(t, dir, "new.go", "package main\n")
	}
	cut := Relations{Candidates: []string{"a.go::Run", "b.go::Run"}, SeedsCut: true}
	const want = "ambiguous: at least 2 symbols match Run; pass one as query:\na.go::Run\nb.go::Run\n-- callers of Run: cut (name lookup), not verified; index fresh\n"
	if got := renderRelations("callers", "Run", CompactStyle{}, cut); got != want {
		t.Errorf("got %q\nwant %q", got, want)
	}
}
