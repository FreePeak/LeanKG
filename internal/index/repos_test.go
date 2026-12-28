package index

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func mkdirs(t *testing.T, root string, dirs ...string) {
	t.Helper()
	for _, d := range dirs {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

func TestFindReposWalkRules(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	mkdirs(t, root, "amber/.git", "amber/inner/.git", "group/birch/.git", "worktree", ".hidden/x/.git", "node_modules/dep/.git", "plain/src")
	mkdirs(t, outside, "far/.git")
	if err := os.WriteFile(filepath.Join(root, "worktree", ".git"), []byte("gitdir: elsewhere\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "far"), filepath.Join(root, "linked")); err != nil {
		t.Fatal(err)
	}
	got := FindRepos(context.Background(), root)
	if !slices.Equal(got.Paths, []string{"amber", "group/birch"}) || len(got.Limits) != 0 {
		t.Errorf("%+v", got)
	}
}

func TestFindReposSaysWhichLimitWasHit(t *testing.T) {
	root := t.TempDir()
	mkdirs(t, root, "a/b/c/d/e/.git", "f/g/h/i/j/k/.git", "m/.git", "n/.git")
	got := FindRepos(context.Background(), root)
	if !slices.Equal(got.Paths, []string{"a/b/c/d/e", "m", "n"}) || !slices.Equal(got.Limits, []string{depthLimit}) {
		t.Errorf("depth: %+v", got)
	}
	if got := findRepos(context.Background(), root, 2); len(got.Paths) != 2 || !slices.Contains(got.Limits, countLimit) {
		t.Errorf("count: %+v", got)
	}
	ended, cancel := context.WithCancel(context.Background())
	cancel()
	if got := FindRepos(ended, root); len(got.Paths) != 0 || !slices.Equal(got.Limits, []string{timeLimit}) {
		t.Errorf("time: %+v", got)
	}
}
