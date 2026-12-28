package core

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/gitobj/gittest"
	"github.com/FreePeak/LeanKG/internal/store"
)

// failedChecks are the two ways git status cannot say what is uncommitted.
var failedChecks = []struct {
	why   string
	check func(context.Context, string) ([]string, error)
}{
	{"git status failed", func(context.Context, string) ([]string, error) {
		return nil, errors.New("exit status 128")
	}},
	{"git status took over 1 s", func(ctx context.Context, _ string) ([]string, error) {
		<-ctx.Done()
		return nil, errors.New("signal: killed")
	}},
}

// uncheckedQuestions ask every verb, for a name the index holds and one it
// does not.
var uncheckedQuestions = []struct {
	action, query string
	miss          bool
}{
	{"", "Alpha", false},
	{"exact", "Alpha", false},
	{"callers", "Beta", false},
	{"callers", "Area", false}, // several symbols, each answered
	{"callers", "Run", false},  // too many symbols: the candidates
	{"callees", "Alpha", false},
	{"impact", "Beta", false},
	{"implementers", "Shape", false},
	{"path", "Alpha", false},
	{"context", "Alpha", false},
	{actionEntrypoints, "", false},
	{"", "Nothingness", true},
	{"callers", "Nothingness", true},
	{"context", "Nothingness", true},
	{"path", "Nothingness", true},
}

func uncheckedRepo(t *testing.T) string {
	t.Helper()
	dir := gitRepoWithFile(t)
	gittest.WriteFile(t, dir, "chain.go", "package main\n\ntype Shape interface{ Area() int }\n\ntype Box struct{}\n\nfunc (Box) Area() int { return 0 }\n\nfunc Alpha() { Beta() }\n\nfunc Beta() {}\n")
	gittest.WriteFile(t, dir, "many.go", "package main\n\ntype K struct{}\ntype L struct{}\ntype M struct{}\ntype N struct{}\n\nfunc (K) Run() {}\nfunc (L) Run() {}\nfunc (M) Run() {}\nfunc (N) Run() {}\n")
	gittest.Git(t, dir, "add", ".")
	gittest.Git(t, dir, "commit", "-m", "chain")
	return dir
}

func ask(t *testing.T, e *Engine, action, query, format string) Answer {
	t.Helper()
	req := QueryRequest{Action: action, Query: query, Format: format}
	if action == "path" {
		req.Args = map[string]any{"to": "Beta"}
	}
	ans, err := e.QueryAnswer(context.Background(), req)
	if err != nil {
		t.Fatalf("%q %q %s: %v", action, query, format, err)
	}
	return ans
}

// A tree git could not check is not known to be clean: no answer says it is
// fresh or complete.
func TestAnUncheckedTreeIsNeverFresh(t *testing.T) {
	dir := uncheckedRepo(t)
	for _, failed := range failedChecks {
		e := indexedEngine(t, dir)
		e.worktree.check = failed.check
		index := "index unchecked, " + failed.why
		stamped := func(name string, out map[string]any) {
			t.Helper()
			if out["freshness"] != store.FreshnessPossiblyStale || out["index_unchecked"] != failed.why {
				t.Errorf("%s: freshness %v, index_unchecked %v", name, out["freshness"], out["index_unchecked"])
			}
		}
		for _, q := range uncheckedQuestions {
			name := failed.why + ": " + q.action + " " + q.query
			ans := ask(t, e, q.action, q.query, FormatCompact)
			if !strings.Contains(ans.Text, index) || strings.Contains(ans.Text, "complete") || strings.Contains(ans.Text, "index fresh") ||
				!q.miss && !strings.Contains(ans.Text, "not verified") {
				t.Errorf("%s:\n%s", name, ans.Text)
			}
			// The raw answer is what accounting reads; a relation miss holds
			// no freshness at all.
			if _, ok := ans.Raw["freshness"]; ok {
				stamped(name+" (raw)", ans.Raw)
			}
			stamped(name+" (json)", ask(t, e, q.action, q.query, "").Raw)
		}
		status, err := e.Status(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		stamped(failed.why+": status", status)
	}
}

// A store behind HEAD is worse news than a tree that was not checked.
func TestBehindOutranksAnUncheckedTree(t *testing.T) {
	dir := uncheckedRepo(t)
	e := indexedEngine(t, dir)
	e.worktree.check = failedChecks[0].check
	gittest.WriteFile(t, dir, "later.go", "package main\n\nfunc Later() {}\n")
	gittest.Git(t, dir, "add", ".")
	gittest.Git(t, dir, "commit", "-m", "later")
	for _, q := range uncheckedQuestions {
		text := ask(t, e, q.action, q.query, FormatCompact).Text
		if !strings.Contains(text, "index behind") || strings.Contains(text, "unchecked") {
			t.Errorf("%s %s:\n%s", q.action, q.query, text)
		}
	}
}

// Without git there is no tree to check.
func TestAProjectWithoutGitHasNoTreeToCheck(t *testing.T) {
	dir := t.TempDir()
	gittest.WriteFile(t, dir, "chain.go", "package main\n\nfunc Alpha() { Beta() }\n\nfunc Beta() {}\n")
	e := indexedEngine(t, dir)
	e.worktree.check = failedChecks[0].check
	if text := ask(t, e, "callers", "Beta", FormatCompact).Text; !strings.Contains(text, "complete; index fresh") {
		t.Errorf("compact:\n%s", text)
	}
	out := ask(t, e, "callers", "Beta", "").Raw
	if v, ok := out["index_unchecked"]; ok || out["freshness"] != store.FreshnessFresh {
		t.Errorf("json: freshness %v, index_unchecked %v", out["freshness"], v)
	}
}
