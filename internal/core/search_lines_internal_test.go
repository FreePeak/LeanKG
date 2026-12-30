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

// In a parent folder the lines under the rows take only what the rows of every
// repository leave of the budget.
func TestExtraLinesNeverCostARowOfAParentFolder(t *testing.T) {
	gittest.SkipWithoutGit(t)
	home := t.TempDir()
	t.Setenv("LEANKG_HOME", home)
	t.Setenv("LEANKG_PORTFOLIO_DB", filepath.Join(home, "portfolio.db"))
	ctx, parent := context.Background(), t.TempDir()
	// a, c and d have few rows with long lines under them, more together than
	// the room kept for the footer; b has many rows with none.
	many := func(n int, format string) string {
		src := "package x\n"
		for i := range n {
			src += fmt.Sprintf(format, i)
		}
		return src + "\nfunc post() {}\n"
	}
	long := many(3, "\nfunc Settle%d() {\n\tpost() // the walrus entry of the settle run, written once for each of the books\n}\n")
	for repo, src := range map[string]string{
		"a": long, "c": long, "d": long,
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
	lines, first := storedLines(el)
	if got := bodyLine(el, lines, first, 0, held); got != "  :2 | int zebrafish;\n" {
		t.Errorf("body line = %q", got)
	}
}

// Without git no row is marked, so only the file on disk says whether a line
// still stands where the index has it.
func TestNoExtraLinesTheFileNoLongerHolds(t *testing.T) {
	dir := t.TempDir()
	const src = "package main\n\nfunc Settle() {\n\tledger() // walrus\n}\n\nfunc ledger() {}\n"
	gittest.WriteFile(t, dir, "settle.go", src)
	e := indexedEngine(t, dir)
	ask := func() string {
		got, _, err := e.Compact(context.Background(), QueryRequest{Query: "Settle walrus", Style: CompactStyle{CLI: true}})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := ask(); !strings.Contains(got, "\n  :4 | ledger() // walrus\n  calls: ledger\n") {
		t.Fatalf("an unchanged file has both lines:\n%s", got)
	}
	gittest.WriteFile(t, dir, "settle.go", "// moved\n"+src)
	if got := ask(); strings.Contains(got, "\n  ") {
		t.Errorf("edited: a line under a row:\n%s", got)
	}
	if err := os.Remove(filepath.Join(dir, "settle.go")); err != nil {
		t.Fatal(err)
	}
	if got := ask(); strings.Contains(got, "\n  ") {
		t.Errorf("deleted: a line under a row:\n%s", got)
	}
}

// A clipped element stands when its whole lines do: the cut last one is none of
// them, however long it is.
func TestAClippedElementStandsByItsWholeLines(t *testing.T) {
	dir := t.TempDir()
	whole := "int f(void) {\n" + strings.Repeat("int pad;\n", 900)
	last := strings.Repeat("x", 200)
	gittest.WriteFile(t, dir, "a.c", whole+last+" tail\n}\n")
	el := store.Element{FilePath: "a.c", LineStart: 1, LineEnd: 903, Content: whole + last}
	lines, first := (&Engine{projectDir: dir}).standing(el, map[string][]string{})
	if first != 1 || len(lines) != 901 {
		t.Errorf("%d lines from %d", len(lines), first)
	}
}
