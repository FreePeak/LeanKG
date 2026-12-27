package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/gitobj/gittest"
	"github.com/FreePeak/LeanKG/internal/projects"
	"github.com/FreePeak/LeanKG/internal/store"
)

// pushLink commits name in the writer beside checkout as a symlink to target.
func pushLink(t *testing.T, checkout, name, target string) {
	t.Helper()
	writer := filepath.Join(filepath.Dir(checkout), "writer")
	link := filepath.Join(writer, name)
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	gittest.Git(t, writer, "add", "-f", name)
	gittest.Git(t, writer, "commit", "-m", name)
	gittest.Git(t, writer, "push", "origin", "HEAD")
}

// A pushed link at .leankg, or at a file the index writes there, would carry a
// hub's writes out of the checkout: the index refuses.
func TestWebhookIndexWritesNothingThroughAPushedLink(t *testing.T) {
	for _, name := range []string{".leankg", ".leankg/config.json", ".leankg/leankg.db"} {
		t.Run(name, func(t *testing.T) {
			exe, checkout, push := hubCheckout(t)
			outside := t.TempDir()
			run := updateAndIndex(exe, func(string) []string { return os.Environ() })
			target := filepath.Join(outside, "planted")
			if name == ".leankg" { // git replaces the indexed directory only when it is ignored
				target = outside
				push(".gitignore", ".leankg\n")
				if _, err := run(context.Background(), checkout); err != nil {
					t.Fatal(err)
				}
			}
			pushLink(t, checkout, name, target)
			_, err := run(context.Background(), checkout)
			if err == nil || !strings.Contains(err.Error(), "resolves outside the project") {
				t.Errorf("run = %v, want a refusal that says the link leaves the project", err)
			}
			if left, _ := os.ReadDir(outside); len(left) != 0 {
				t.Errorf("the index wrote outside the checkout: %v", left)
			}
		})
	}
}

// A user's own .leankg may be a link, to another disk for instance.
func TestLocalIndexFollowsItsOwnLeanKGLink(t *testing.T) {
	isolate(t)
	dir, elsewhere := t.TempDir(), t.TempDir()
	gittest.WriteFile(t, dir, "a.go", "package a\n\nfunc A() {}\n")
	if err := os.Symlink(elsewhere, filepath.Join(dir, ".leankg")); err != nil {
		t.Fatal(err)
	}
	if _, stderr, code := runCLI(t, "index", dir, "--no-embed"); code != 0 {
		t.Fatalf("index: exit %d: %s", code, stderr)
	}
	if _, err := os.Stat(filepath.Join(elsewhere, "config.json")); err != nil {
		t.Errorf("the index did not write through the user's own link: %v", err)
	}
}

// A .leankg link into another project is an anchor too: a shared server opens
// neither that project's store nor its memory through it.
func TestSharedServerOpensNoProjectThroughALeanKGLink(t *testing.T) {
	isolate(t)
	base := t.TempDir()
	victim := indexedProject(t, base, "victim", "VictimSecret")
	alpha := filepath.Join(base, "alpha")
	gittest.WriteFile(t, alpha, "alpha.go", "package alpha\n")
	if err := os.Symlink(filepath.Join(victim, ".leankg"), filepath.Join(alpha, ".leankg")); err != nil {
		t.Fatal(err)
	}
	router := projects.NewRouter(t.TempDir(), projects.Config{ExtraDirs: []string{victim, alpha}, Mode: store.RO, EngineName: store.EngineSQLite})
	t.Cleanup(func() { _ = router.Close() })
	p, release, err := router.Open(context.Background(), alpha)
	if err == nil {
		defer release()
		found, _ := p.Store.(store.Backend).FindExact(context.Background(), "VictimSecret")
		t.Fatalf("opened alpha through the link, %d of the victim's symbol found", len(found))
	}
	if !strings.Contains(err.Error(), "resolves outside the project") {
		t.Errorf("open = %v, want a refusal that says the link leaves the project", err)
	}
}
