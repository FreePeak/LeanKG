package gitobj

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/FreePeak/LeanKG/internal/gitobj/gittest"
)

// hostileRepo has two commits, a signed-looking HEAD, attributes naming the
// drivers x and y, and a changed a.go whose index entry is stale.
func hostileRepo(t *testing.T, attrs string) (root, base, head string) {
	t.Helper()
	root = t.TempDir()
	gittest.Git(t, root, "init", "-q")
	gittest.WriteFile(t, root, ".gitattributes", attrs)
	gittest.WriteFile(t, root, "a.go", "package a\n")
	gittest.Git(t, root, "add", "-A")
	gittest.Git(t, root, "commit", "-qm", "one")
	base = gittest.Git(t, root, "rev-parse", "HEAD")
	gittest.WriteFile(t, root, "a.go", "package b\n")
	gittest.Git(t, root, "commit", "-qam", "two")
	raw := gittest.Git(t, root, "cat-file", "commit", "HEAD")
	signed := strings.Replace(raw, "\n\n", "\ngpgsig -----BEGIN PGP SIGNATURE-----\n \n abc\n -----END PGP SIGNATURE-----\n\n", 1)
	gittest.WriteFile(t, root, ".git/signed", signed+"\n")
	head = gittest.Git(t, root, "hash-object", "-t", "commit", "-w", ".git/signed")
	gittest.Git(t, root, "update-ref", "HEAD", head)
	gittest.WriteFile(t, root, "a.go", "package c\n")
	return root, base, head
}

// TestReadsRunNothingTheRepositoryConfigNames runs every read-only git call
// LeanKG makes against a repository whose config names a command.
func TestReadsRunNothingTheRepositoryConfigNames(t *testing.T) {
	gittest.SkipWithoutGit(t)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	ctx := context.Background()
	const attrs = "*.go diff=x filter=y\n"
	// config sets key to a command that leaves the mark.
	config := func(keys ...string) func(*testing.T, string, string, string) {
		return func(t *testing.T, root, mark, _ string) {
			for _, k := range keys {
				gittest.Git(t, root, "config", k, "touch '"+mark+"'; cat")
			}
		}
	}
	script := func(t *testing.T, path, mark string) {
		t.Helper()
		if err := os.WriteFile(path, []byte("#!/bin/sh\ntouch '"+mark+"'\nexit 1\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	submodule := func(t *testing.T, root string) string {
		t.Helper()
		sub := filepath.Join(root, "sub")
		gittest.Git(t, root, "init", "-q", "sub")
		gittest.WriteFile(t, sub, ".gitattributes", attrs)
		gittest.WriteFile(t, sub, "s.go", "package s\n")
		gittest.Git(t, sub, "add", "-A")
		gittest.Git(t, sub, "commit", "-qm", "s1")
		gittest.Git(t, root, "add", "sub")
		gittest.Git(t, root, "commit", "-qm", "sub")
		return sub
	}
	cases := []struct {
		name, attrs string
		arm         func(t *testing.T, root, mark, head string)
	}{
		{"diff.x.textconv", attrs, config("diff.x.textconv")},
		{"diff.x.command", attrs, config("diff.x.command")},
		{"diff.external", attrs, config("diff.external")},
		{"core.fsmonitor", attrs, config("core.fsmonitor")},
		{"filter.y.clean", attrs, config("filter.y.clean")},
		{"filter.y.process", attrs, config("filter.y.process")},
		{"filter.a=b.clean", "*.go filter=a=b\n", config("filter.a=b.clean")},
		{"filter in an included file", attrs, func(t *testing.T, root, mark, _ string) {
			gittest.WriteFile(t, root, ".git/extra", "[filter \"y\"]\n\tclean = \"touch '"+mark+"'; cat\"\n")
			gittest.Git(t, root, "config", "include.path", "extra")
		}},
		{"core.pager", attrs, config("core.pager", "pager.diff", "pager.log", "pager.status")},
		{"core.sshCommand", attrs, config("core.sshCommand")},
		{"core.hooksPath post-index-change", attrs, func(t *testing.T, root, mark, _ string) {
			script(t, filepath.Join(root, ".git", "post-index-change"), mark)
			gittest.Git(t, root, "config", "core.hooksPath", filepath.Join(root, ".git"))
		}},
		{"log.showSignature gpg.program", attrs, func(t *testing.T, root, mark, _ string) {
			p := filepath.Join(root, ".git", "gpg.sh")
			script(t, p, mark)
			gittest.Git(t, root, "config", "gpg.program", p)
			gittest.Git(t, root, "config", "log.showSignature", "true")
		}},
		{"submodule filter.y.clean", attrs, func(t *testing.T, root, mark, _ string) {
			sub := submodule(t, root)
			gittest.WriteFile(t, sub, "s.go", "package t\n")
			config("filter.y.clean")(t, sub, mark, "")
		}},
		{"submodule diff.x.textconv", attrs, func(t *testing.T, root, mark, _ string) {
			sub := submodule(t, root)
			gittest.WriteFile(t, sub, "s.go", "package t\n")
			gittest.Git(t, sub, "commit", "-qam", "s2")
			gittest.Git(t, root, "commit", "-qam", "bump")
			config("diff.x.textconv")(t, sub, mark, "")
			gittest.Git(t, root, "config", "diff.submodule", "diff")
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root, base, head := hostileRepo(t, tc.attrs)
			mark := filepath.Join(t.TempDir(), "ran")
			tc.arm(t, root, mark, head)
			tip := gittest.Git(t, root, "rev-parse", "HEAD")
			if tip != head {
				base = tip + "~1"
			}
			// The calls made outside this package, with their arguments.
			command := func(args ...string) func() {
				return func() { _ = Command(ctx, root, args...).Run() }
			}
			calls := map[string]func(){
				"rev-parse": func() { _, _, _ = ResolveCommit(ctx, root, "HEAD") },
				"ls-tree":   func() { _, _ = ListHEAD(ctx, root) },
				"cat-file": func() {
					if rd, err := NewReader(ctx, root); err == nil {
						_, _ = rd.Read(tip)
						_ = rd.Close()
					}
				},
				"status dirty":    func() { _, _ = DirtyPaths(ctx, root) },
				"status worktree": func() { _, _ = WorktreeChanges(ctx, root) },
				"diff":            func() { _, _ = DiffHunks(ctx, root, base, "HEAD") },
				"log":             func() { _, _ = History(ctx, root, HistoryOptions{}) },
				"merge-base":      func() { _, _ = IsAncestor(ctx, root, base) },
				"ls-files":        command("ls-files", "--error-unmatch", "--", "a.go"),
				"log -1":          command("log", "-1", "--format=%ct"),
			}
			var ran []string
			for name, call := range calls {
				_ = os.Remove(mark)
				// A new mtime keeps the index entry stale.
				later := time.Now().Add(time.Hour)
				if err := os.Chtimes(filepath.Join(root, "a.go"), later, later); err != nil {
					t.Fatal(err)
				}
				call()
				if _, err := os.Stat(mark); err == nil {
					ran = append(ran, name)
				}
			}
			slices.Sort(ran)
			if len(ran) > 0 {
				t.Errorf("the configured command ran on: %q", ran)
			}
		})
	}
}

// A filter the user configures themselves, as Git LFS does, still runs: without
// it every file it stores would read as changed. A repository that redefines it
// gets the user's command, not its own.
func TestStatusKeepsTheUsersFilter(t *testing.T) {
	gittest.SkipWithoutGit(t)
	global := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(global, []byte("[filter \"up\"]\n\tclean = tr a-z A-Z\n\trequired = true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", global)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	root := t.TempDir()
	// gittest.Git switches the global config off, so set the filter locally
	// for the commit.
	gittest.Git(t, root, "init", "-q")
	gittest.Git(t, root, "config", "filter.up.clean", "tr a-z A-Z")
	gittest.WriteFile(t, root, ".gitattributes", "f filter=up\n")
	gittest.WriteFile(t, root, "f", "abc\n")
	gittest.Git(t, root, "add", "-A")
	gittest.Git(t, root, "commit", "-qm", "one")
	gittest.Git(t, root, "config", "--unset", "filter.up.clean")
	mark := filepath.Join(t.TempDir(), "ran")
	for i, own := range []string{"", "touch '" + mark + "'; cat"} {
		if own != "" {
			gittest.Git(t, root, "config", "filter.up.clean", own)
		}
		later := time.Now().Add(time.Duration(i+1) * time.Hour)
		if err := os.Chtimes(filepath.Join(root, "f"), later, later); err != nil {
			t.Fatal(err)
		}
		if got, err := WorktreeChanges(context.Background(), root); err != nil || len(got) != 0 {
			t.Fatalf("own %q: WorktreeChanges = %v, %v; want none", own, got, err)
		}
	}
	if _, err := os.Stat(mark); err == nil {
		t.Fatal("the repository's filter ran")
	}
}

// GIT_CONFIG makes `git config` read that file alone, hiding the repository's
// filter from the probe that turns it off.
func TestStatusIgnoresAnInheritedGitConfig(t *testing.T) {
	gittest.SkipWithoutGit(t)
	root, _, _ := hostileRepo(t, "*.go filter=y\n")
	mark := filepath.Join(t.TempDir(), "ran")
	gittest.Git(t, root, "config", "filter.y.clean", "touch '"+mark+"'; cat")
	other := filepath.Join(t.TempDir(), "other")
	gittest.WriteFile(t, filepath.Dir(other), "other", "")
	t.Setenv("GIT_CONFIG", other)
	_, _ = DirtyPaths(context.Background(), root)
	if _, err := os.Stat(mark); err == nil {
		t.Fatal("the repository's filter ran")
	}
}

// Git before 2.31 ignores GIT_CONFIG_COUNT: the fixed settings still hold, and
// a status that would need it to turn a filter off fails instead.
func TestAGitWithoutConfigCountRunsNothing(t *testing.T) {
	gittest.SkipWithoutGit(t)
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	root, _, _ := hostileRepo(t, "*.go filter=y\n")
	mark := filepath.Join(t.TempDir(), "ran")
	gittest.Git(t, root, "config", "core.fsmonitor", "touch '"+mark+"'; false")
	old := t.TempDir()
	if err := os.WriteFile(filepath.Join(old, "git"), []byte("#!/bin/sh\nunset GIT_CONFIG_COUNT\nexec '"+real+"' \"$@\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", old+string(os.PathListSeparator)+os.Getenv("PATH"))
	ctx := context.Background()
	if _, err := DirtyPaths(ctx, root); err != nil {
		t.Fatalf("no filter of its own: %v", err)
	}
	gittest.Git(t, root, "config", "filter.y.clean", "touch '"+mark+"'; cat")
	stale(t, root, "a.go")
	if got, err := DirtyPaths(ctx, root); err == nil {
		t.Errorf("DirtyPaths = %v, want an error", got)
	}
	if _, err := os.Stat(mark); err == nil {
		t.Fatal("a configured command ran")
	}
}
