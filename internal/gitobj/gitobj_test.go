package gitobj

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/FreePeak/LeanKG/internal/gitobj/gittest"
)

// newFixtureRepo builds the repository the tests read: committed regular files,
// a symlink, a space-named file, and a nested repo recorded as a gitlink. Then it
// makes uncommitted edits that HEAD reads must ignore.
func newFixtureRepo(t *testing.T) string {
	t.Helper()
	gittest.SkipWithoutGit(t)
	root := t.TempDir()
	gittest.Git(t, root, "init", "-q")
	gittest.WriteFile(t, root, "a.go", "package a\n")
	gittest.WriteFile(t, root, "dir/b.py", "print('b')\n")
	gittest.WriteFile(t, root, "sp ace.go", "package sp\n")
	gittest.WriteFile(t, root, ".gitignore", "ignored.go\n")
	if err := os.Symlink("a.go", filepath.Join(root, "link.go")); err != nil {
		t.Fatal(err)
	}

	nested := filepath.Join(root, "nested")
	gittest.Git(t, root, "init", "-q", "nested")
	gittest.WriteFile(t, nested, "n.go", "package n\n")
	gittest.Git(t, nested, "add", "n.go")
	gittest.Git(t, nested, "commit", "-q", "-m", "nested")

	gittest.Git(t, root, "add", ".gitignore", "a.go", "dir/b.py", "sp ace.go", "link.go", "nested")
	gittest.Git(t, root, "commit", "-q", "-m", "fixture")

	gittest.WriteFile(t, root, "a.go", "package a // dirty\n")
	gittest.WriteFile(t, root, "untracked.go", "package u\n")
	gittest.WriteFile(t, root, "ignored.go", "package i\n")
	return root
}

func TestListHEADCommittedRegularFilesOnly(t *testing.T) {
	root := newFixtureRepo(t)

	blobs, err := ListHEAD(context.Background(), root)
	if err != nil {
		t.Fatalf("ListHEAD: %v", err)
	}

	var paths []string
	byPath := map[string]Blob{}
	for _, b := range blobs {
		paths = append(paths, b.Path)
		byPath[b.Path] = b
	}
	slices.Sort(paths)
	want := []string{".gitignore", "a.go", "dir/b.py", "sp ace.go"}
	if !slices.Equal(paths, want) {
		t.Fatalf("paths = %q, want %q", paths, want)
	}

	a := byPath["a.go"]
	if wantSize := int64(len("package a\n")); a.Size != wantSize {
		t.Fatalf("a.go Size = %d, want %d", a.Size, wantSize)
	}
	if wantOID := gittest.Git(t, root, "rev-parse", "HEAD:a.go"); a.OID != wantOID {
		t.Fatalf("a.go OID = %s, want %s", a.OID, wantOID)
	}
}

func TestReaderReadsCommittedContent(t *testing.T) {
	root := newFixtureRepo(t)
	aOID := gittest.Git(t, root, "rev-parse", "HEAD:a.go")
	bOID := gittest.Git(t, root, "rev-parse", "HEAD:dir/b.py")

	r, err := NewReader(context.Background(), root)
	if err != nil {
		t.Fatalf("NewReader: %v", err)
	}

	got, err := r.Read(aOID)
	if err != nil {
		t.Fatalf("Read(a.go): %v", err)
	}
	if string(got) != "package a\n" {
		t.Fatalf("Read(a.go) = %q, want the committed %q (not the dirty working copy)", got, "package a\n")
	}

	got, err = r.Read(bOID)
	if err != nil {
		t.Fatalf("Read(dir/b.py) after a.go: %v", err)
	}
	if want := "print('b')\n"; string(got) != want {
		t.Fatalf("Read(dir/b.py) = %q, want %q", got, want)
	}

	if _, err := r.Read("0000000000000000000000000000000000000000"); err == nil {
		t.Fatal("Read(missing oid) returned no error")
	}

	if err := r.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
}

func TestListHEADUnbornHEAD(t *testing.T) {
	gittest.SkipWithoutGit(t)
	root := t.TempDir()
	gittest.Git(t, root, "init", "-q")
	gittest.WriteFile(t, root, "f.go", "package f\n")

	_, err := ListHEAD(context.Background(), root)
	if !errors.Is(err, ErrNoHEAD) {
		t.Fatalf("ListHEAD on unborn HEAD: err = %v, want ErrNoHEAD", err)
	}
}

func TestIsRepoRoot(t *testing.T) {
	root := newFixtureRepo(t)
	ctx := context.Background()

	if !IsRepoRoot(ctx, root) {
		t.Errorf("IsRepoRoot(repo root) = false, want true")
	}
	if IsRepoRoot(ctx, filepath.Join(root, "dir")) {
		t.Errorf("IsRepoRoot(subdirectory of repo) = true, want false")
	}
	if IsRepoRoot(ctx, t.TempDir()) {
		t.Errorf("IsRepoRoot(non-git directory) = true, want false")
	}
	// The same root reached through a symlink must still match. On macOS
	// TempDir sits under /var, a symlink to /private/var.
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(root, link); err != nil {
		t.Fatal(err)
	}
	if !IsRepoRoot(ctx, link) {
		t.Errorf("IsRepoRoot(symlink to repo root) = false, want true")
	}
}

func TestIsRepoRootRelativeDir(t *testing.T) {
	root := newFixtureRepo(t)
	t.Chdir(root)

	if !IsRepoRoot(context.Background(), ".") {
		t.Errorf("IsRepoRoot(\".\") in repo root = false, want true")
	}
}

// TestCommittedGitDir pins the git dir a watcher reads HEAD moves from: a
// repository root with a commit reports its own git dir, an unborn repository
// reports none, and a linked worktree (its .git is a file) reports its own git
// dir under the common repository's worktrees/.
func TestCommittedGitDir(t *testing.T) {
	gittest.SkipWithoutGit(t)
	ctx := context.Background()

	t.Run("repo root with commit", func(t *testing.T) {
		root := t.TempDir()
		gittest.Git(t, root, "init", "-q")
		gittest.WriteFile(t, root, "a.go", "package a\n")
		gittest.Git(t, root, "add", "a.go")
		gittest.Git(t, root, "commit", "-q", "-m", "init")

		dir, ok, err := CommittedGitDir(ctx, root)
		if err != nil || !ok {
			t.Fatalf("CommittedGitDir = (%q, %v, %v), want ok", dir, ok, err)
		}
		if want := gittest.Git(t, root, "rev-parse", "--absolute-git-dir"); dir != want {
			t.Fatalf("dir = %q, want %q", dir, want)
		}
	})

	t.Run("unborn repository", func(t *testing.T) {
		root := t.TempDir()
		gittest.Git(t, root, "init", "-q")

		dir, ok, err := CommittedGitDir(ctx, root)
		if err != nil || ok {
			t.Fatalf("CommittedGitDir = (%q, %v, %v), want not ok and no error", dir, ok, err)
		}
	})

	t.Run("linked worktree", func(t *testing.T) {
		root := t.TempDir()
		gittest.Git(t, root, "init", "-q")
		gittest.WriteFile(t, root, "a.go", "package a\n")
		gittest.Git(t, root, "add", "a.go")
		gittest.Git(t, root, "commit", "-q", "-m", "init")
		wt := filepath.Join(t.TempDir(), "wt")
		gittest.Git(t, root, "worktree", "add", "-q", wt)

		dir, ok, err := CommittedGitDir(ctx, wt)
		if err != nil || !ok {
			t.Fatalf("CommittedGitDir = (%q, %v, %v), want ok", dir, ok, err)
		}
		if want := gittest.Git(t, wt, "rev-parse", "--absolute-git-dir"); dir != want {
			t.Fatalf("dir = %q, want the worktree's own git dir %q", dir, want)
		}
		if filepath.Base(filepath.Dir(dir)) != "worktrees" || filepath.Base(dir) != "wt" {
			t.Fatalf("dir = %q, want .../worktrees/wt", dir)
		}
	})
}

// A cancel that kills the cat-file process surfaces as context.Canceled, not
// as the broken pipe the read hits, so the caller's interrupt branch sees it.
func TestReaderCancelReportsContextCanceled(t *testing.T) {
	root := newFixtureRepo(t)
	aOID := gittest.Git(t, root, "rev-parse", "HEAD:a.go")

	ctx, cancel := context.WithCancel(context.Background())
	r, err := NewReader(ctx, root)
	if err != nil {
		t.Fatalf("NewReader: %v", err)
	}
	cancel()
	_ = r.cmd.Wait() // the cancel has killed cat-file once Wait returns

	if _, err := r.Read(aOID); !errors.Is(err, context.Canceled) {
		t.Fatalf("Read after cancel: err = %v, want context.Canceled", err)
	}
}

// AGENTS.md: ctx is the first parameter and is never stored in a struct. The
// Reader outlives no call, so it keeps only what it reads from ctx.
func TestReaderDoesNotStoreContext(t *testing.T) {
	ctxType := reflect.TypeFor[context.Context]()
	rt := reflect.TypeFor[Reader]()
	for i := range rt.NumField() {
		if f := rt.Field(i); f.Type == ctxType {
			t.Fatalf("Reader.%s stores a context.Context; keep ctx.Err or pass ctx per call", f.Name)
		}
	}
}

// twoCommitRepo builds a repository with two commits on main and returns its
// root with the ids of the first and the second commit.
func twoCommitRepo(t *testing.T) (root, first, second string) {
	t.Helper()
	gittest.SkipWithoutGit(t)
	root = t.TempDir()
	gittest.Git(t, root, "init", "-q")
	gittest.WriteFile(t, root, "a.go", "package a\n")
	gittest.Git(t, root, "add", ".")
	gittest.Git(t, root, "commit", "-q", "-m", "one")
	first = gittest.Git(t, root, "rev-parse", "HEAD")
	gittest.WriteFile(t, root, "b.go", "package b\n")
	gittest.Git(t, root, "add", ".")
	gittest.Git(t, root, "commit", "-q", "-m", "two")
	second = gittest.Git(t, root, "rev-parse", "HEAD")
	return root, first, second
}

// TestHeadCommitReadsTheRefWithoutGit: the head id of a branch is read from the
// repository files, so the common answer does not run a git subprocess. With no
// git binary on PATH the read still succeeds.
func TestHeadCommitReadsTheRefWithoutGit(t *testing.T) {
	root, _, second := twoCommitRepo(t)
	t.Setenv("PATH", "")
	got, ok, err := HeadCommit(context.Background(), root)
	if err != nil || !ok || got != second {
		t.Fatalf("HeadCommit with no git on PATH = %q, %v, %v; want %q, true, nil", got, ok, err, second)
	}
}

// TestHeadCommitMatchesGitAcrossLayouts: the file read agrees with
// `git rev-parse HEAD` for a branch, a detached HEAD, packed refs, a linked
// worktree (whose branch lives in the common dir) and an unborn HEAD.
func TestHeadCommitMatchesGitAcrossLayouts(t *testing.T) {
	ctx := context.Background()
	root, first, second := twoCommitRepo(t)
	check := func(name, dir, want string) {
		t.Helper()
		got, ok, err := HeadCommit(ctx, dir)
		if err != nil || !ok || got != want {
			t.Fatalf("%s: HeadCommit = %q, %v, %v; want %q, true, nil", name, got, ok, err, want)
		}
	}
	check("branch", root, second)

	gittest.Git(t, root, "checkout", "-q", "--detach", first)
	check("detached", root, first)

	gittest.Git(t, root, "checkout", "-q", "main")
	gittest.Git(t, root, "pack-refs", "--all")
	check("packed ref", root, second)

	wt := filepath.Join(t.TempDir(), "wt")
	gittest.Git(t, root, "worktree", "add", "-q", "-b", "side", wt, first)
	check("linked worktree", wt, first)

	unborn := t.TempDir()
	gittest.Git(t, unborn, "init", "-q")
	if got, ok, err := HeadCommit(ctx, unborn); err != nil || ok {
		t.Fatalf("unborn: HeadCommit = %q, %v, %v; want no head and no error", got, ok, err)
	}

	t.Setenv("GIT_DIR", filepath.Join(root, ".git"))
	check("GIT_DIR set", root, second)
}

// TestHeadCommitDefersToGitForLocationEnv: GIT_DIR, GIT_COMMON_DIR and
// GIT_NAMESPACE move where git reads HEAD and its refs from, so a file read can
// answer for another repository. With one of them set the file read must decline,
// and HeadCommit must answer what git answers under the same environment.
func TestHeadCommitDefersToGitForLocationEnv(t *testing.T) {
	ctx := context.Background()
	root, _, _ := twoCommitRepo(t)
	other, _, _ := twoCommitRepo(t)

	t.Run("GIT_COMMON_DIR", func(t *testing.T) {
		t.Setenv("GIT_COMMON_DIR", filepath.Join(other, ".git"))
		if _, ok := readHeadRef(root); ok {
			t.Fatal("readHeadRef answered from the files with GIT_COMMON_DIR set; want ok=false")
		}
		want := gittest.Git(t, root, "rev-parse", "HEAD")
		got, ok, err := HeadCommit(ctx, root)
		if err != nil || !ok || got != want {
			t.Fatalf("HeadCommit = %q, %v, %v; want git's %q, true, nil", got, ok, err, want)
		}
	})

	t.Run("GIT_NAMESPACE", func(t *testing.T) {
		t.Setenv("GIT_NAMESPACE", "ns")
		if _, ok := readHeadRef(root); ok {
			t.Fatal("readHeadRef answered from the files with GIT_NAMESPACE set; want ok=false")
		}
		want := gittest.Git(t, root, "rev-parse", "HEAD")
		got, ok, err := HeadCommit(ctx, root)
		if err != nil || !ok || got != want {
			t.Fatalf("HeadCommit = %q, %v, %v; want git's %q, true, nil", got, ok, err, want)
		}
	})

	t.Run("empty GIT_DIR", func(t *testing.T) {
		// Git treats an empty GIT_DIR as set, not unset: it is not a repository.
		t.Setenv("GIT_DIR", "")
		if _, ok := readHeadRef(root); ok {
			t.Fatal("readHeadRef answered from the files with an empty GIT_DIR set; want ok=false")
		}
		if got, ok, err := HeadCommit(ctx, root); err != nil || ok {
			t.Fatalf("HeadCommit = %q, %v, %v; want no head and no error", got, ok, err)
		}
	})
}

// TestPointerTargetAndCommonDir pins the two gitdir reads that the HEAD path and
// ccmemory share: a .git file names its gitdir in git's exact "gitdir: " form,
// and a gitdir's commondir file names the shared git directory.
func TestPointerTargetAndCommonDir(t *testing.T) {
	base := t.TempDir()

	wt := filepath.Join(base, "wt")
	gittest.WriteFile(t, wt, ".git", "gitdir: ../main/.git/worktrees/wt\n")
	gitdir, ok := PointerTarget(wt, filepath.Join(wt, ".git"))
	if want := filepath.Join(base, "main", ".git", "worktrees", "wt"); !ok || gitdir != want {
		t.Fatalf("PointerTarget = %q, %v; want %q, true", gitdir, ok, want)
	}

	// git rejects "gitdir:" without the space ("invalid gitfile format"), so a
	// pointer written that way must not name a directory.
	nospace := filepath.Join(base, "nospace")
	gittest.WriteFile(t, nospace, ".git", "gitdir:/abs\n")
	if got, ok := PointerTarget(nospace, filepath.Join(nospace, ".git")); ok {
		t.Fatalf("PointerTarget(no space after colon) = %q, true; want false", got)
	}

	gittest.WriteFile(t, gitdir, "commondir", "../..\n")
	common, ok := CommonDir(gitdir)
	if want := filepath.Join(base, "main", ".git"); !ok || common != want {
		t.Fatalf("CommonDir = %q, %v; want %q, true", common, ok, want)
	}
	if got, ok := CommonDir(filepath.Join(base, "main", ".git")); ok {
		t.Fatalf("CommonDir of a main git dir = %q, true; want false", got)
	}
}
