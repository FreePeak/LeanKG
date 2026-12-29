package core

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/gitobj/gittest"
	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/portfolioreg"

	"github.com/FreePeak/LeanKG/internal/store"
)

// A changed file or an index behind HEAD may have moved the line, so none is
// given.
func TestNoBodyLineOfAStaleElement(t *testing.T) {
	els := []store.Element{{Name: "notes", LineStart: 1, LineEnd: 2, Content: "# notes\nledger"}}
	rows := []string{"a.md:1 notes | # notes\n"}
	for _, c := range []struct {
		name string
		hit  map[string]any
		resp map[string]any
		want string
	}{
		{"fresh", map[string]any{}, map[string]any{}, "  :2 | ledger\n"},
		{"file changed", map[string]any{"file_changed": true}, map[string]any{}, ""},
		{"index behind", map[string]any{}, map[string]any{"head_sync": store.HeadSyncStale}, ""},
	} {
		got, err := (&Engine{}).rowExtras(context.Background(), QueryRequest{Query: "notes ledger"}, c.resp, []map[string]any{c.hit}, els, rows)
		if err != nil || got[0] != c.want {
			t.Errorf("%s: %q, %v; want %q", c.name, got, err, c.want)
		}
	}
}

// A calls line holds names, so a parent folder's answer puts no repository in
// front of one that a file is called too.
func TestUnderRepoLeavesACallsLine(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "build"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	const line = "  calls: run, build"
	if got := underRepo(line, "svc", dir); got != line {
		t.Errorf("got %q", got)
	}
}

// A row of a changed file has neither a body line nor a calls line.
func TestNoExtraLinesOfAChangedFile(t *testing.T) {
	gittest.SkipWithoutGit(t)
	dir := gitRepoWithFile(t)
	const src = "package main\n\nfunc Settle() {\n\tledger() // walrus\n}\n\nfunc ledger() {}\n"
	gittest.WriteFile(t, dir, "settle.go", src)
	gittest.Git(t, dir, "add", ".")
	gittest.Git(t, dir, "commit", "-m", "settle")
	e := indexedEngine(t, dir)
	e.worktree.ttl = 0
	ask := func() string {
		got, _, err := e.Compact(context.Background(), QueryRequest{Query: "Settle walrus", Style: CompactStyle{CLI: true}})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := ask(); !strings.Contains(got, "\n  :4 | ledger() // walrus\n  calls: ledger\n") {
		t.Fatalf("a clean tree has both lines:\n%s", got)
	}
	gittest.WriteFile(t, dir, "settle.go", "// moved\n"+src)
	got := ask()
	row, rest, _ := strings.Cut(got[strings.Index(got, "settle.go:3 Settle"):], "\n")
	if !strings.Contains(row, "(file changed)") || strings.HasPrefix(rest, "  ") {
		t.Errorf("want a marked row and no line under it:\n%s", got)
	}
}

// In a parent folder the lines under the rows take only what the rows of every
// repository leave of the budget.
func TestExtraLinesNeverCostARowOfAParentFolder(t *testing.T) {
	gittest.SkipWithoutGit(t)
	home := t.TempDir()
	t.Setenv("LEANKG_HOME", home)
	t.Setenv("LEANKG_PORTFOLIO_DB", filepath.Join(home, "portfolio.db"))
	ctx, parent := context.Background(), t.TempDir()
	// a has few rows with long lines under them, b many rows with none.
	many := func(n int, format string) string {
		src := "package x\n"
		for i := range n {
			src += fmt.Sprintf(format, i)
		}
		return src + "\nfunc post() {}\n"
	}
	for repo, src := range map[string]string{
		"a": many(3, "\nfunc Settle%d() {\n\tpost() // the walrus entry of the settle run, written once for each of the books\n}\n"),
		"b": many(9, "\nfunc SettleWalrus%d() {}\n"),
	} {
		dir := filepath.Join(parent, repo)
		gittest.WriteFile(t, dir, "x.go", src)
		gittest.Git(t, dir, "init", "-q")
		gittest.Git(t, dir, "add", ".")
		gittest.Git(t, dir, "commit", "-qm", "init")
		st, err := store.OpenBackend(ctx, store.OpenOptions{ProjectDir: dir, Mode: store.RW})
		if err != nil {
			t.Fatal(err)
		}
		if err := st.Migrate(ctx); err != nil {
			t.Fatal(err)
		}
		if _, err := index.IndexDir(ctx, st, dir); err != nil {
			t.Fatal(err)
		}
		if _, err := store.RefreshInventory(ctx, st); err != nil {
			t.Fatal(err)
		}
		if err := portfolioreg.RegisterAfterIndex(ctx, portfolioreg.Options{}, st, dir); err != nil {
			t.Fatal(err)
		}
		_ = st.Close()
	}
	below, ok := FindBelow(ctx, parent, "", Options{})
	if !ok {
		t.Fatal("no repository below")
	}
	ask := func(maxBytes int) (answer string, rows []string) {
		got, _, err := below.Compact(ctx, QueryRequest{Query: "settle walrus", Style: CompactStyle{CLI: true, maxBytes: maxBytes}})
		if err != nil {
			t.Fatal(err)
		}
		for _, l := range strings.Split(got, "\n") {
			if !strings.HasPrefix(l, "  ") {
				rows = append(rows, l)
			}
		}
		return got, rows
	}
	whole, want := ask(1 << 20)
	if !strings.Contains(whole, "\n  calls: post\n") {
		t.Fatalf("nothing under a row, so nothing to measure:\n%s", whole)
	}
	room := len(strings.Join(want, "\n")) + belowRoom
	got, rows := ask(room)
	if !slices.Equal(rows, want) || len(got) > room {
		t.Errorf("%d bytes of %d:\n%s\nwant every row of\n%s", len(got), room, got, strings.Join(want, "\n"))
	}
}

// Nothing is above line 1 to be a doc comment, and a last line that the bound
// may have cut is not shown as a whole one.
func TestNumbersOfAClippedElement(t *testing.T) {
	el := store.Element{Name: "stdio.h", LineStart: 1, LineEnd: 2000,
		Content: "#include <stdio.h>\nint zebrafish;\n" + strings.Repeat("int pad;\n", 900) + "return yes"}
	if got := SourceLine(el, 2); got != "int zebrafish;" {
		t.Errorf("line 2 = %q", got)
	}
	if got := SourceLine(el, 903); got != "" {
		t.Errorf("the cut last line = %q", got)
	}
	held := store.HeldWords("zebrafish")
	if got := bodyLine(el, 0, held); got != "  :2 | int zebrafish;\n" {
		t.Errorf("body line = %q", got)
	}
}
