package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestMemoryRememberSupersedeForgetVerbs(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("LEANKG_HOME", filepath.Join(home, ".leankg"))
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv("LEANKG_MEMORY_EXCLUDE_FILE", filepath.Join(home, "absent"))
	ctx := context.Background()
	repo := t.TempDir()
	note := func(name string) string {
		return filepath.Join(home, ".leankg", "memory", "notes", "global", name+".md")
	}

	if err := cmdMemory(ctx, []string{"remember", "editor", "--type", "user", "--dir", repo, "kumquat", "editor"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(note("editor")); err != nil {
		t.Fatal(err)
	}
	if err := cmdMemory(ctx, []string{"supersede", "editor", "editor-2", "kumquat editor two", "--dir", repo, "--json"}); err != nil {
		t.Fatal(err)
	}
	if err := cmdMemory(ctx, []string{"forget", "editor-2", "--dir", repo}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(note("editor-2")); !os.IsNotExist(err) {
		t.Errorf("forgotten note still there: %v", err)
	}
	for _, bad := range [][]string{{"remember", "x"}, {"forget"}, {"supersede", "a", "b"}} {
		if err := cmdMemory(ctx, bad); err == nil {
			t.Errorf("%v: want a usage error", bad)
		}
	}
}
