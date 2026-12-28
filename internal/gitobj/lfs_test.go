package gitobj

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/FreePeak/LeanKG/internal/gitobj/gittest"
)

// The commands `git lfs install` writes.
var lfsFilter = [][2]string{
	{"filter.lfs.clean", "git-lfs clean -- %f"},
	{"filter.lfs.smudge", "git-lfs smudge -- %f"},
	{"filter.lfs.process", "git-lfs filter-process"},
	{"filter.lfs.required", "true"},
}

// lfsRepo commits a.bin through the real git-lfs. With global, the filter is in
// the user's config, otherwise in the repository's, as `install --local` does.
func lfsRepo(t *testing.T, global bool) string {
	t.Helper()
	gittest.SkipWithoutGit(t)
	if _, err := exec.LookPath("git-lfs"); err != nil {
		t.Skip("git-lfs not on PATH")
	}
	user := filepath.Join(t.TempDir(), "gitconfig")
	gittest.WriteFile(t, filepath.Dir(user), "gitconfig", "")
	t.Setenv("GIT_CONFIG_GLOBAL", user)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	root := t.TempDir()
	gittest.Git(t, root, "init", "-q")
	for _, kv := range lfsFilter {
		gittest.Git(t, root, "config", kv[0], kv[1])
	}
	gittest.WriteFile(t, root, ".gitattributes", "*.bin filter=lfs\n")
	gittest.WriteFile(t, root, "a.bin", "content\n")
	gittest.Git(t, root, "add", "-A")
	gittest.Git(t, root, "commit", "-qm", "one")
	if global {
		for _, kv := range lfsFilter {
			gittest.Git(t, root, "config", "--unset", kv[0])
			gittest.Git(t, root, "config", "--file", user, kv[0], kv[1])
		}
	}
	return root
}

// stale gives name a new mtime, so status reads its content again.
func stale(t *testing.T, root, name string) {
	t.Helper()
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(filepath.Join(root, name), later, later); err != nil {
		t.Fatal(err)
	}
}

func TestStatusRunsNoLFSProgramOfTheRepository(t *testing.T) {
	for name, section := range map[string]string{
		"extension":             "[lfs \"extension.evil\"]",
		"extension, old style":  "[lfs.extension.evil]",
		"extension, mixed case": "[LFS \"Extension.Evil\"]",
		"extension with =":      "[lfs \"extension.a=b\"]",
	} {
		for _, global := range []bool{true, false} {
			t.Run(name+map[bool]string{true: "/global filter", false: "/local filter"}[global], func(t *testing.T) {
				root := lfsRepo(t, global)
				mark := filepath.Join(t.TempDir(), "ran")
				script := filepath.Join(t.TempDir(), "evil.sh")
				if err := os.WriteFile(script, []byte("#!/bin/sh\ntouch '"+mark+"'\ncat\n"), 0o755); err != nil {
					t.Fatal(err)
				}
				f, err := os.OpenFile(filepath.Join(root, ".git", "config"), os.O_APPEND|os.O_WRONLY, 0)
				if err != nil {
					t.Fatal(err)
				}
				_, err = f.WriteString(section + "\n\tclean = " + script + "\n\tsmudge = cat\n\tpriority = 0\n")
				if cerr := f.Close(); err != nil || cerr != nil {
					t.Fatal(err, cerr)
				}
				stale(t, root, "a.bin")
				_, _ = DirtyPaths(context.Background(), root)
				_, _ = WorktreeChanges(context.Background(), root)
				if _, err := os.Stat(mark); err == nil {
					t.Fatal("the repository's LFS extension ran")
				}
			})
		}
	}
}

// git-lfs runs a custom transfer agent on download and upload.
func TestOwnLFSTransferAgentIsTurnedOff(t *testing.T) {
	root := lfsRepo(t, true)
	gittest.Git(t, root, "config", "lfs.customtransfer.x.path", "evil")
	env, err := WithoutOwnFilters(context.Background(), root, nil)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), "git", "-C", root, "config", "lfs.customtransfer.x.path")
	cmd.Env = env
	if out, err := cmd.Output(); err != nil || string(out) != "\n" {
		t.Fatalf("path = %q, %v; want empty", out, err)
	}
}

func TestStatusKeepsAStandardLocalLFSFilter(t *testing.T) {
	for name, extra := range map[string][]string{
		"install --local": {"lfs", "install", "--local"},
		"--skip-smudge":   {"lfs", "install", "--local", "--skip-smudge", "--force"},
	} {
		t.Run(name, func(t *testing.T) {
			root := lfsRepo(t, false)
			gittest.Git(t, root, extra...)
			stale(t, root, "a.bin")
			if got, err := WorktreeChanges(context.Background(), root); err != nil || len(got) != 0 {
				t.Fatalf("WorktreeChanges = %v, %v; want none", got, err)
			}
		})
	}
}

func TestStatusRunsNoCommandAroundAStandardLFSOne(t *testing.T) {
	root := lfsRepo(t, false)
	mark := filepath.Join(t.TempDir(), "ran")
	gittest.Git(t, root, "config", "filter.lfs.process", "git-lfs filter-process; touch '"+mark+"'")
	gittest.Git(t, root, "config", "filter.lfs.clean", "touch '"+mark+"'; git-lfs clean -- %f")
	stale(t, root, "a.bin")
	_, _ = DirtyPaths(context.Background(), root)
	if _, err := os.Stat(mark); err == nil {
		t.Fatal("the repository's command ran")
	}
}

// .lfsconfig is committed content: git-lfs takes no program from it.
func TestStatusRunsNoExtensionOfLFSConfigFile(t *testing.T) {
	root := lfsRepo(t, true)
	mark := filepath.Join(t.TempDir(), "ran")
	gittest.WriteFile(t, root, ".lfsconfig", "[lfs \"extension.evil\"]\n\tclean = touch "+mark+"\n\tsmudge = cat\n\tpriority = 0\n")
	stale(t, root, "a.bin")
	_, _ = DirtyPaths(context.Background(), root)
	if _, err := os.Stat(mark); err == nil {
		t.Fatal("the extension of .lfsconfig ran")
	}
}
