package core

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/FreePeak/LeanKG/internal/gitobj/gittest"
	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/store"
)

// worktreeFixture is an indexed git repository with two committed Go files and
// an ignore rule, plus an engine whose worktree check is never cached.
func worktreeFixture(t *testing.T) (*Engine, string) {
	t.Helper()
	dir := gitRepoWithFile(t)
	gittest.WriteFile(t, dir, "other.go", "package main\n\nfunc Other() {}\n")
	gittest.WriteFile(t, dir, ".gitignore", "ignored.go\n")
	gittest.Git(t, dir, "add", ".")
	gittest.Git(t, dir, "commit", "-m", "second")
	e := indexedEngine(t, dir)
	e.worktree.ttl = 0
	return e, dir
}

func indexedEngine(t *testing.T, dir string) *Engine {
	t.Helper()
	ctx := context.Background()
	st, err := store.OpenBackend(ctx, store.OpenOptions{DBPath: filepath.Join(t.TempDir(), "leankg.db"), Mode: store.RW})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := index.IndexDir(ctx, st, dir); err != nil {
		t.Fatal(err)
	}
	if _, err := store.RefreshInventory(ctx, st); err != nil {
		t.Fatal(err)
	}
	return New(st, Options{ProjectDir: dir})
}

// checkFirst answers an exact lookup only once git status has started.
type checkFirst struct {
	store.Backend
	t       *testing.T
	started chan struct{}
}

func (s checkFirst) FindExact(ctx context.Context, name string) ([]store.Element, error) {
	select {
	case <-s.started:
	case <-time.After(10 * time.Second):
		s.t.Error("git status did not start beside the lookup")
	}
	return s.Backend.FindExact(ctx, name)
}

// A search runs git status beside its lookups, once.
func TestQueryRunsGitStatusBeside(t *testing.T) {
	e, _ := worktreeFixture(t)
	started := make(chan struct{})
	check := e.worktree.check
	e.worktree.check = func(ctx context.Context, root string) ([]string, error) {
		close(started) // a second run panics
		return check(ctx, root)
	}
	e.st = checkFirst{Backend: e.st, t: t, started: started}
	if _, err := e.Query(context.Background(), QueryRequest{Query: "Main"}); err != nil {
		t.Fatal(err)
	}
}

// bothAnswers returns a query answer and a status payload.
func bothAnswers(t *testing.T, e *Engine) (query, status map[string]any) {
	t.Helper()
	query, err := e.Query(context.Background(), QueryRequest{Query: "Main"})
	if err != nil {
		t.Fatal(err)
	}
	status, err = e.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return query, status
}

func assertNoWorktree(t *testing.T, e *Engine) {
	t.Helper()
	q, s := bothAnswers(t, e)
	for _, out := range []map[string]any{q, s} {
		if v, ok := out["worktree"]; ok {
			t.Fatalf("worktree = %v; want the field left out", v)
		}
	}
	for _, h := range hitsOf(q) {
		if _, ok := h["file_changed"]; ok {
			t.Fatalf("hit marked changed: %v", h)
		}
	}
}

func assertDirty(t *testing.T, e *Engine, paths ...string) {
	t.Helper()
	q, s := bothAnswers(t, e)
	for _, out := range []map[string]any{q, s} {
		wt, ok := out["worktree"].(map[string]any)
		if !ok {
			t.Fatalf("no worktree field; keys: %v", keysOf(out))
		}
		sample, _ := wt["sample"].([]string)
		if wt["dirty"] != true || wt["files"] != len(paths) || !slices.Equal(sample, paths[:min(len(paths), 5)]) || wt["guidance"] == "" {
			t.Fatalf("worktree = %v; want %v", wt, paths)
		}
		if out["head_sync"] != wantHeadSyncMatch {
			t.Fatalf("head_sync changed: %v", out["head_sync"])
		}
	}
	// status speaks for the whole index; a query only for the files it names.
	if s["freshness"] != store.FreshnessPossiblyStale {
		t.Fatalf("status freshness = %v on a dirty tree", s["freshness"])
	}
	want := store.FreshnessFresh
	for _, h := range hitsOf(q) {
		if path, _ := h["file_path"].(string); slices.Contains(paths, path) {
			want = store.FreshnessPossiblyStale
		}
	}
	if q["freshness"] != want {
		t.Fatalf("query freshness = %v; want %s", q["freshness"], want)
	}
}

// An answer is not fresh when a file it names changed, whatever the shape it
// names it in; an unrelated edit leaves it fresh.
func TestFreshnessFollowsTheFilesOfTheAnswer(t *testing.T) {
	e, dir := worktreeFixture(t)
	gittest.WriteFile(t, dir, "other.go", "package main\n\nfunc Other() { _ = 1 }\n")
	ask := func(req QueryRequest, want string) {
		t.Helper()
		out, err := e.Query(context.Background(), req)
		if err != nil {
			t.Fatal(err)
		}
		if out["freshness"] != want {
			t.Errorf("%+v: freshness = %v; want %s", req, out["freshness"], want)
		}
	}
	ask(QueryRequest{Query: "Main"}, store.FreshnessFresh)
	ask(QueryRequest{Query: "Other"}, store.FreshnessPossiblyStale)
	// Named only inside a qualified name, not in a file_path.
	ask(QueryRequest{Action: "context", Query: "other.go::Other"}, store.FreshnessPossiblyStale)
}

func TestWorktreeCleanTreeOmitsTheField(t *testing.T) {
	e, _ := worktreeFixture(t)
	assertNoWorktree(t, e)
}

func TestWorktreeModifiedTrackedFileMarksItsHit(t *testing.T) {
	e, dir := worktreeFixture(t)
	gittest.WriteFile(t, dir, "main.go", "package main\n\n// moved\n\nfunc Main() {}\n")
	assertDirty(t, e, "main.go")

	q, _ := bothAnswers(t, e)
	hits := hitsOf(q)
	if len(hits) == 0 || hits[0]["file_changed"] != true {
		t.Fatalf("hit in a changed file is not marked: %v", hits)
	}
	other, err := e.Query(context.Background(), QueryRequest{Query: "Other"})
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range hitsOf(other) {
		if h["file_path"] == "other.go" && h["file_changed"] != nil {
			t.Fatalf("hit in an unchanged file is marked: %v", h)
		}
	}
}

func TestWorktreeDeletedAndUntrackedFiles(t *testing.T) {
	e, dir := worktreeFixture(t)
	if err := os.Remove(filepath.Join(dir, "other.go")); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a.go", "b.go", "c.go", "d.go", "e.go"} {
		gittest.WriteFile(t, dir, name, "package main\n")
	}
	assertDirty(t, e, "a.go", "b.go", "c.go", "d.go", "e.go", "other.go")
}

func TestWorktreeIgnoredAndUnindexableFilesStayClean(t *testing.T) {
	e, dir := worktreeFixture(t)
	for _, name := range []string{"ignored.go", "app.bin", ".scratch.go", "node_modules/x.js"} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		gittest.WriteFile(t, dir, name, "x\n")
	}
	assertNoWorktree(t, e)
}

func TestWorktreeNeverTakesTheIndexLock(t *testing.T) {
	e, dir := worktreeFixture(t)
	gittest.WriteFile(t, dir, ".git/index.lock", "")
	gittest.WriteFile(t, dir, "new.go", "package main\n")
	assertDirty(t, e, "new.go")
}

func TestWorktreeGitMissingFailsOpen(t *testing.T) {
	e, dir := worktreeFixture(t)
	gittest.WriteFile(t, dir, "new.go", "package main\n")
	t.Setenv("PATH", t.TempDir())
	assertNoWorktree(t, e)
}

func TestWorktreeCheckIsCached(t *testing.T) {
	e, dir := worktreeFixture(t)
	e.worktree.ttl = worktreeTTL
	assertNoWorktree(t, e)
	gittest.WriteFile(t, dir, "new.go", "package main\n")
	assertNoWorktree(t, e)
}

func TestWorktreeNonGitProjectIsUnchanged(t *testing.T) {
	dir := t.TempDir()
	gittest.WriteFile(t, dir, "main.go", "package main\n\nfunc Main() {}\n")
	assertNoWorktree(t, indexedEngine(t, dir))
}

// A check that times out or fails is not retried on the next cache window, so
// a repository where git status is too slow costs one query the wait, not all.
func TestWorktreeFailedCheckBacksOff(t *testing.T) {
	e, _ := worktreeFixture(t)
	calls := 0
	e.worktree.check = func(context.Context, string) ([]string, error) {
		calls++
		return nil, context.DeadlineExceeded
	}
	assertNoWorktree(t, e)
	assertNoWorktree(t, e)
	if calls != 1 {
		t.Fatalf("check ran %d times; want 1 until the backoff passes", calls)
	}
	e.worktree.backoff, e.worktree.next = 0, time.Time{}
	assertNoWorktree(t, e)
	if calls < 2 {
		t.Fatal("check was not retried after the backoff")
	}
}

// A changed file off the path may hold a shorter one.
func TestPathIsDirtyWhenAnyIndexedFileChanged(t *testing.T) {
	e, dir := worktreeFixture(t)
	gittest.WriteFile(t, dir, "chain.go", "package main\n\nfunc A() { B() }\nfunc B() {}\n")
	gittest.Git(t, dir, "add", ".")
	gittest.Git(t, dir, "commit", "-m", "chain")
	e = indexedEngine(t, dir)
	e.worktree.ttl = 0
	gittest.WriteFile(t, dir, "other.go", "package main\n\nfunc Other() { B() }\n")
	ans, err := e.QueryAnswer(context.Background(), QueryRequest{Action: "path", Query: "A", Format: FormatCompact, Args: map[string]any{"to": "B"}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(ans.Text, "index dirty") {
		t.Errorf("a changed file off the path:\n%s", ans.Text)
	}
}
