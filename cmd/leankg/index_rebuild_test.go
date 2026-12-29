package main

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/gitobj/gittest"
	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/store"
)

// indexedRepo is an indexed git repository with two directories, under a
// scratch home and registry.
func indexedRepo(t *testing.T) string {
	t.Helper()
	gittest.SkipWithoutGit(t)
	dir := writeSourceTree(t, 4)
	gittest.WriteFile(t, dir, "sub/b.go", "package sub\n\nfunc B() {}\n")
	gittest.Git(t, dir, "init", "-q")
	gittest.Git(t, dir, "add", ".")
	gittest.Git(t, dir, "commit", "-q", "-m", "init")
	if err := cmdIndex(context.Background(), []string{dir}); err != nil {
		t.Fatal(err)
	}
	return dir
}

func addGhost(t *testing.T, dir string) {
	t.Helper()
	st, err := openStore(context.Background(), dir, "", store.RW)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.UpsertElements(context.Background(), []store.Element{{QualifiedName: "sub/b.go::ghost", ElementType: "function", Name: "ghost", FilePath: "sub/b.go"}}); err != nil {
		t.Fatal(err)
	}
}

func hasGhost(t *testing.T, dir string) bool {
	t.Helper()
	st, err := openStore(context.Background(), dir, "", store.RO)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	els, err := st.FindExact(context.Background(), "ghost")
	if err != nil {
		t.Fatal(err)
	}
	return len(els) > 0
}

func isolateIndex(t *testing.T) {
	t.Helper()
	t.Setenv("LEANKG_HOME", t.TempDir())
	t.Setenv("LEANKG_PORTFOLIO_DB", t.TempDir()+"/portfolio.db")
}

func TestIndexRebuildExtractsUnchangedFilesAgain(t *testing.T) {
	isolateIndex(t)
	dir := indexedRepo(t)
	addGhost(t, dir)
	if err := cmdIndex(context.Background(), []string{dir}); err != nil || !hasGhost(t, dir) {
		t.Fatalf("an update must leave an unchanged file alone: %v", err)
	}
	if err := cmdIndex(context.Background(), []string{"--rebuild", dir}); err != nil {
		t.Fatal(err)
	}
	if hasGhost(t, dir) {
		t.Error("the wrong fact survived the rebuild")
	}
}

func TestIndexAllRunsEveryIndexedProjectOfTheRegistry(t *testing.T) {
	needCLI(t)
	isolateIndex(t)
	a, b, gone := indexedRepo(t), indexedRepo(t), indexedRepo(t)
	addGhost(t, a)
	addGhost(t, b)
	if err := os.RemoveAll(gone); err != nil {
		t.Fatal(err)
	}
	if err := cmdIndex(context.Background(), []string{"--all", "--rebuild"}); err != nil {
		t.Fatal(err)
	}
	if hasGhost(t, a) || hasGhost(t, b) {
		t.Error("--all left a project out")
	}
	if _, err := os.Stat(gone); !os.IsNotExist(err) {
		t.Errorf("--all created a removed project: %v", err)
	}
	if err := cmdIndex(context.Background(), []string{"--all", a}); err == nil {
		t.Error("--all with a directory was accepted")
	}
}

// The dashboard runs `index --stop-on-eof` and closes its input to stop it.
func TestIndexStopsWhenItsInputCloses(t *testing.T) {
	isolateIndex(t)
	dir := indexedRepo(t)
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	_ = w.Close()
	stdin := os.Stdin
	os.Stdin = r
	defer func() { os.Stdin = stdin }()
	err = cmdIndex(context.Background(), []string{"--stop-on-eof", "--rebuild", dir})
	// The pipe is read on another goroutine: a tree this small can finish first.
	if err != nil && !errors.Is(err, index.ErrBudget) {
		t.Fatal(err)
	}
}

func TestIndexForTheDashboardDoesNotWaitForTheLock(t *testing.T) {
	isolateIndex(t)
	dir := indexedRepo(t)
	unlock, err := index.Lock(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	err = cmdIndex(context.Background(), []string{"--stop-on-eof", dir})
	if err == nil || !strings.Contains(err.Error(), "another LeanKG process is indexing this project") {
		t.Fatalf("err = %v", err)
	}
}
