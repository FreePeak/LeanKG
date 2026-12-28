package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/FreePeak/LeanKG/internal/gitobj/gittest"
	"github.com/FreePeak/LeanKG/internal/portfolioreg"
	"github.com/FreePeak/LeanKG/internal/store"
)

func hasIndex(t *testing.T, dir string) bool {
	t.Helper()
	probe := store.NewProbe(store.EngineSQLite)
	defer probe.Close()
	yes, err := probe.Indexed(context.Background(), dir, "")
	if err != nil {
		t.Fatal(err)
	}
	return yes
}

// In the shared store the file is there for every folder, indexed or not.
func TestARegisteredFolderIsNotTakenAsIndexed(t *testing.T) {
	isolateIndex(t)
	t.Setenv(store.StoreLayoutEnv, "")
	indexedRepo(t) // the shared store exists
	only := t.TempDir()
	gittest.WriteFile(t, only, "a.go", "package a\n")
	ctx := context.Background()
	if err := cmdRegisterProject(ctx, []string{only}); err != nil {
		t.Fatal(err)
	}
	rows, err := portfolioreg.Projects(ctx, portfolioOptions("", "."))
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, p := range rows {
		if filepath.Base(p.Dir) != filepath.Base(only) {
			continue
		}
		found = true
		if p.LastIndexed != nil {
			t.Errorf("registering stamped a folder with no index: %s", *p.LastIndexed)
		}
	}
	if !found {
		t.Fatal("not registered")
	}
	if err := cmdIndex(ctx, []string{"--all"}); err != nil {
		t.Fatal(err)
	}
	if hasIndex(t, only) {
		t.Error("--all indexed a folder that was only registered")
	}
}

func TestIndexAllSkipsTheHomeFolderAndItsParents(t *testing.T) {
	isolateIndex(t)
	above, other := indexedRepo(t), indexedRepo(t)
	home := filepath.Join(above, "sub")
	if err := cmdIndex(context.Background(), []string{home}); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{above, home, other} {
		addGhost(t, dir)
	}
	was := userHomeDir
	userHomeDir = func() (string, error) { return home, nil }
	defer func() { userHomeDir = was }()
	if err := cmdIndex(context.Background(), []string{"--all", "--rebuild"}); err != nil {
		t.Fatal(err)
	}
	if !hasGhost(t, above) || !hasGhost(t, home) {
		t.Error("--all indexed the home folder or its parent")
	}
	if hasGhost(t, other) {
		t.Error("--all left the other project out")
	}
	if _, err := os.Stat(home); err != nil {
		t.Fatal(err)
	}
}

// An index of a folder without code is an index: an update finds it.
func TestAnIndexWithoutCodeIsStillAnIndex(t *testing.T) {
	isolateIndex(t)
	t.Setenv(store.StoreLayoutEnv, "")
	dir := t.TempDir()
	gittest.WriteFile(t, dir, "notes.txt", "nothing to parse\n")
	if hasIndex(t, dir) {
		t.Fatal("indexed before any run")
	}
	if err := cmdIndex(context.Background(), []string{dir}); err != nil {
		t.Fatal(err)
	}
	if !hasIndex(t, dir) {
		t.Error("the run left no index")
	}
}
