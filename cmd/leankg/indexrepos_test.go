package main

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/gitobj/gittest"
)

// printed runs f and returns what it wrote to standard output.
func printed(t *testing.T, f func() error) (string, error) {
	t.Helper()
	file, err := os.Create(filepath.Join(t.TempDir(), "out"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	was := os.Stdout
	os.Stdout = file
	ran := f()
	os.Stdout = was
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(file)
	if err != nil {
		t.Fatal(err)
	}
	return string(out), ran
}

func TestIndexReposIndexesEachRepository(t *testing.T) {
	needCLI(t)
	gittest.SkipWithoutGit(t)
	isolateIndex(t)
	suite := t.TempDir()
	for _, name := range []string{"amber", "birch", "group/cedar"} {
		dir := filepath.Join(suite, name)
		gittest.WriteFile(t, dir, "a.go", "package a\n\nfunc A() {}\n")
		gittest.Git(t, dir, "init", "-q")
		gittest.Git(t, dir, "add", ".")
		gittest.Git(t, dir, "commit", "-qm", "init")
	}
	if err := cmdIndex(context.Background(), []string{filepath.Join(suite, "amber")}); err != nil {
		t.Fatal(err)
	}
	run := func() error { return cmdIndex(context.Background(), []string{"--repos", suite}) }
	out, err := printed(t, run)
	if err != nil || !strings.Contains(out, "2 new, 1 updated") {
		t.Fatalf("%v\n%s", err, out)
	}
	// A file where the store folder belongs fails that repository only.
	broken := filepath.Join(suite, "birch", ".leankg")
	if err := os.RemoveAll(broken); err != nil {
		t.Fatal(err)
	}
	gittest.WriteFile(t, filepath.Join(suite, "birch"), ".leankg", "not a folder\n")
	out, err = printed(t, run)
	if err == nil || !strings.Contains(err.Error(), "1 of 3 repositories failed") || !strings.Contains(out, "0 new, 2 updated") {
		t.Errorf("%v\n%s", err, out)
	}
}
