package gitobj

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/gitobj/gittest"
)

// commitAll stages every change in root, commits it and returns the commit id.
func commitAll(t *testing.T, root, msg string) string {
	t.Helper()
	gittest.Git(t, root, "add", "-A")
	gittest.Git(t, root, "commit", "-q", "-m", msg)
	return gittest.Git(t, root, "rev-parse", "HEAD")
}

// newDiffRepo builds a repository whose first commit holds files. It returns the
// root and that base commit id.
func newDiffRepo(t *testing.T, files map[string]string) (root, base string) {
	t.Helper()
	gittest.SkipWithoutGit(t)
	root = t.TempDir()
	gittest.Git(t, root, "init", "-q")
	for name, body := range files {
		gittest.WriteFile(t, root, name, body)
	}
	return root, commitAll(t, root, "base")
}

func TestDiffHunksAddedAndModifiedRanges(t *testing.T) {
	root, base := newDiffRepo(t, map[string]string{"b.go": "1\n2\n3\n4\n5\n"})
	gittest.WriteFile(t, root, "b.go", "1\ntwo\n3\nfour\n5\nx\n")
	gittest.WriteFile(t, root, "c.go", "a\nb\nc\n")
	head := commitAll(t, root, "head")

	got, err := DiffHunks(context.Background(), root, base, head)
	if err != nil {
		t.Fatalf("DiffHunks: %v", err)
	}
	want := []FileHunks{
		{Path: "b.go", Ranges: []LineRange{{2, 2}, {4, 4}, {6, 6}}},
		{Path: "c.go", Ranges: []LineRange{{1, 3}}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("hunks = %+v, want %+v", got, want)
	}
}

func TestDiffHunksRenameReportsNewPath(t *testing.T) {
	root, base := newDiffRepo(t, map[string]string{"old.go": "1\n2\n3\n4\n5\n"})
	gittest.Git(t, root, "mv", "old.go", "new.go")
	gittest.WriteFile(t, root, "new.go", "1\n2\nthree\n4\n5\n")
	head := commitAll(t, root, "rename")

	got, err := DiffHunks(context.Background(), root, base, head)
	if err != nil {
		t.Fatalf("DiffHunks: %v", err)
	}
	want := []FileHunks{{Path: "new.go", Ranges: []LineRange{{3, 3}}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("hunks = %+v, want %+v", got, want)
	}
}

func TestDiffHunksDeletedFileOmitted(t *testing.T) {
	root, base := newDiffRepo(t, map[string]string{"gone.go": "x\n", "keep.go": "1\n2\n"})
	gittest.Git(t, root, "rm", "-q", "gone.go")
	gittest.WriteFile(t, root, "keep.go", "1\nchanged\n")
	head := commitAll(t, root, "delete")

	got, err := DiffHunks(context.Background(), root, base, head)
	if err != nil {
		t.Fatalf("DiffHunks: %v", err)
	}
	want := []FileHunks{{Path: "keep.go", Ranges: []LineRange{{2, 2}}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("hunks = %+v, want %+v", got, want)
	}
}

func TestDiffHunksPureDeletionAnchorsOnLineBefore(t *testing.T) {
	root, base := newDiffRepo(t, map[string]string{"f.go": "1\n2\n3\n4\n5\n", "g.go": "1\n2\n3\n"})
	gittest.WriteFile(t, root, "f.go", "1\n2\n5\n") // "@@ -3,2 +2,0 @@": anchor is line 2
	gittest.WriteFile(t, root, "g.go", "2\n3\n")    // "@@ -1 +0,0 @@": anchor is line 1
	head := commitAll(t, root, "delete lines")

	got, err := DiffHunks(context.Background(), root, base, head)
	if err != nil {
		t.Fatalf("DiffHunks: %v", err)
	}
	want := []FileHunks{
		{Path: "f.go", Ranges: []LineRange{{2, 2}}},
		{Path: "g.go", Ranges: []LineRange{{1, 1}}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("hunks = %+v, want %+v", got, want)
	}
}

func TestDiffHunksSkipsBinaryFiles(t *testing.T) {
	root, base := newDiffRepo(t, map[string]string{"data.bin": "\x00\x01\x02\n", "text.go": "a\n"})
	gittest.WriteFile(t, root, "data.bin", "\x00\x03\x04\n")
	gittest.WriteFile(t, root, "text.go", "a\nb\n")
	head := commitAll(t, root, "binary")

	got, err := DiffHunks(context.Background(), root, base, head)
	if err != nil {
		t.Fatalf("DiffHunks: %v", err)
	}
	want := []FileHunks{{Path: "text.go", Ranges: []LineRange{{2, 2}}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("hunks = %+v, want %+v", got, want)
	}
}

func TestDiffHunksBadRefIsPrefixedError(t *testing.T) {
	root, _ := newDiffRepo(t, map[string]string{"a.go": "1\n"})

	_, err := DiffHunks(context.Background(), root, "no-such-ref", "HEAD")
	if err == nil || !strings.HasPrefix(err.Error(), "gitobj:") {
		t.Fatalf("err = %v, want a gitobj: error for a bad ref", err)
	}
}

func TestDiffHunksSpaceAndUnicodePaths(t *testing.T) {
	root, base := newDiffRepo(t, map[string]string{"plain.go": "x\n"})
	gittest.WriteFile(t, root, "sp ace.go", "a\n")
	gittest.WriteFile(t, root, "café.go", "b\n")
	head := commitAll(t, root, "names")

	got, err := DiffHunks(context.Background(), root, base, head)
	if err != nil {
		t.Fatalf("DiffHunks: %v", err)
	}
	want := []FileHunks{
		{Path: "café.go", Ranges: []LineRange{{1, 1}}},
		{Path: "sp ace.go", Ranges: []LineRange{{1, 1}}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("hunks = %+v, want %+v", got, want)
	}
}

func TestDirtyPathsListsUncommittedTrackedChanges(t *testing.T) {
	root, _ := newDiffRepo(t, map[string]string{
		"a.go":      "1\n",
		"b.go":      "1\n",
		"sp ace.go": "1\n",
	})
	gittest.WriteFile(t, root, "a.go", "2\n")      // modified, unstaged
	gittest.WriteFile(t, root, "sp ace.go", "2\n") // modified, unstaged, space in name
	gittest.WriteFile(t, root, "b.go", "2\n")      // modified and staged
	gittest.Git(t, root, "add", "b.go")
	gittest.WriteFile(t, root, "new.go", "1\n") // added to the index
	gittest.Git(t, root, "add", "new.go")
	gittest.WriteFile(t, root, "untracked.go", "1\n") // untracked: not listed

	got, err := DirtyPaths(context.Background(), root)
	if err != nil {
		t.Fatalf("DirtyPaths: %v", err)
	}
	slices.Sort(got)
	want := []string{"a.go", "b.go", "new.go", "sp ace.go"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("dirty = %q, want %q", got, want)
	}
}

func TestDirtyPathsCleanRepoIsEmptyNonNil(t *testing.T) {
	root, _ := newDiffRepo(t, map[string]string{"a.go": "1\n"})

	got, err := DirtyPaths(context.Background(), root)
	if err != nil {
		t.Fatalf("DirtyPaths: %v", err)
	}
	if !reflect.DeepEqual(got, []string{}) {
		t.Fatalf("dirty = %#v, want an empty non-nil slice", got)
	}
}

// A ref that starts with a dash is read by git as an option: base "--output=F"
// makes `git diff` write the patch to F and exit 0. Every ref must be refused
// before git runs, and the output file must not appear.
func TestDiffHunksRefusesDashRefBeforeWriting(t *testing.T) {
	root, base := newDiffRepo(t, map[string]string{"b.go": "1\n"})
	out := filepath.Join(t.TempDir(), "patch.diff")

	if _, err := DiffHunks(context.Background(), root, "--output="+out, base); err == nil {
		t.Fatal("DiffHunks with base --output=... returned no error")
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatalf("DiffHunks wrote %s (stat err %v), want no file", out, err)
	}
	if _, err := DiffHunks(context.Background(), root, base, "--output="+out); err == nil {
		t.Fatal("DiffHunks with head --output=... returned no error")
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatalf("DiffHunks wrote %s via head (stat err %v), want no file", out, err)
	}
}
