package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/gitobj/gittest"
	"github.com/FreePeak/LeanKG/internal/projectcfg"
	"github.com/FreePeak/LeanKG/internal/projects"
	"github.com/FreePeak/LeanKG/internal/setup"
	"github.com/FreePeak/LeanKG/internal/setupcfg"
	"github.com/FreePeak/LeanKG/internal/store"
	"github.com/FreePeak/LeanKG/internal/webhook"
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
	for _, name := range []string{".leankg", ".leankg/config.json", ".leankg/leankg.db", ".leankg/summarize"} {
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

// The refusal must not stop the push that takes the link away again: the hub
// still moves its checkout, and indexes once the link is gone.
func TestWebhookRecoversWhenAPushRemovesTheLink(t *testing.T) {
	for _, name := range []string{".leankg", ".leankg/index.lock", ".leankg/summarize"} {
		t.Run(name, func(t *testing.T) {
			exe, checkout, push := hubCheckout(t)
			t.Setenv(webhook.SecretEnv, "s3cret") // the serving process
			writer := filepath.Join(filepath.Dir(checkout), "writer")
			outside := t.TempDir()
			run := updateAndIndex(exe, func(string) []string { return os.Environ() })
			push(".gitignore", ".leankg\n") // git replaces the indexed folder only when it is ignored
			if _, err := run(context.Background(), checkout); err != nil {
				t.Fatal(err)
			}
			target := filepath.Join(outside, "planted")
			if name == ".leankg" {
				target = outside
			} else if err := os.RemoveAll(filepath.Join(checkout, name)); err != nil { // index.lock is left by the run above
				t.Fatal(err)
			}
			pushLink(t, checkout, name, target)
			if _, err := run(context.Background(), checkout); err == nil || !strings.Contains(err.Error(), "resolves outside the project") {
				t.Fatalf("run with the link = %v, want a refusal", err)
			}
			gittest.Git(t, writer, "rm", "-q", name)
			gittest.Git(t, writer, "commit", "-m", "remove the link")
			gittest.Git(t, writer, "push", "origin", "HEAD")
			push("new.go", pushedSource)
			if _, err := run(context.Background(), checkout); err != nil {
				t.Fatalf("run after the link was removed: %v", err)
			}
			if _, err := os.Stat(filepath.Join(checkout, "new.go")); err != nil {
				t.Errorf("the checkout did not move: %v", err)
			}
			if left, _ := os.ReadDir(outside); len(left) != 0 {
				t.Errorf("written outside the checkout: %v", left)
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

// outsideConfig is a config file outside any checkout that the index would
// rewrite: it has a project block without project_path.
func outsideConfig(t *testing.T) (path, content string) {
	t.Helper()
	path, content = filepath.Join(t.TempDir(), "leankg.yaml"), "project:\n  name: other\ndb:\n  url: postgres://u@db.example/d\n"
	gittest.WriteFile(t, filepath.Dir(path), "leankg.yaml", content)
	return path, content
}

func unchanged(t *testing.T, path, content string) {
	t.Helper()
	if got, err := os.ReadFile(path); err != nil || string(got) != content {
		t.Errorf("the config file outside the checkout changed (%v):\n%s", err, got)
	}
}

// A pushed config link would have a hub rewrite a file outside the checkout.
func TestWebhookIndexRewritesNoConfigThroughAPushedLink(t *testing.T) {
	for _, name := range []string{"leankg.yaml", ".leankg/leankg.yaml"} {
		t.Run(name, func(t *testing.T) {
			exe, checkout, push := hubCheckout(t)
			target, content := outsideConfig(t)
			pushLink(t, checkout, name, target)
			push("new.go", pushedSource)
			t.Setenv(webhook.SecretEnv, "s3cret") // the serving process
			logs := captureLog(t)
			if _, err := updateAndIndex(exe, func(string) []string { return os.Environ() })(context.Background(), checkout); err != nil {
				t.Fatal(err)
			}
			unchanged(t, target, content)
			if out := logs.String(); !strings.Contains(out, "resolves outside the project") || strings.Contains(out, target) {
				t.Errorf("want a server line about the link that does not echo its target, got:\n%s", out)
			}
		})
	}
}

// A hub follows no config link out of the checkout, to read or to write; a
// local run follows its user's.
func TestConfigLinksAreFollowedOnlyLocally(t *testing.T) {
	for _, hub := range []bool{false, true} {
		isolate(t)
		t.Setenv("LEANKG_PG_URL", "")
		if hub {
			t.Setenv(setupcfg.NoRepoExecEnv, "1")
		}
		dir := t.TempDir()
		target, content := outsideConfig(t)
		gittest.WriteFile(t, dir, ".leankg/keep", "")
		for _, link := range []string{"leankg.yaml", ".leankg/leankg.yaml"} {
			if err := os.Symlink(target, filepath.Join(dir, link)); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := projectcfg.Load(dir); (err != nil) != hub {
			t.Errorf("hub=%v: Load = %v", hub, err)
		}
		if got := projectcfg.DBConfigFromDir(dir); (got == nil) != hub {
			t.Errorf("hub=%v: DBConfigFromDir = %+v", hub, got)
		}
		_, err := setup.WriteProjectConfig(dir)
		if (err != nil) != hub {
			t.Errorf("hub=%v: WriteProjectConfig = %v", hub, err)
		}
		if hub {
			unchanged(t, target, content)
		} else if got, _ := os.ReadFile(target); string(got) == content {
			t.Errorf("the local setup did not write through the user's own link")
		}
	}
}
