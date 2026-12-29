package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/gitobj/gittest"
)

func parentRepo(t *testing.T, parent, name, source string) string {
	t.Helper()
	dir := filepath.Join(parent, name)
	gittest.WriteFile(t, dir, "src/x.go", source)
	gittest.WriteFile(t, dir, "go.mod", "module example.com/x\n\ngo 1.22\n")
	gittest.Git(t, dir, "init", "-q")
	gittest.Git(t, dir, "add", ".")
	gittest.Git(t, dir, "commit", "-qm", "init")
	return dir
}

func TestQueryAndStatusFromTheParentFolderOfRepositories(t *testing.T) {
	needCLI(t)
	gittest.SkipWithoutGit(t)
	isolateIndex(t)
	ctx := context.Background()
	// A project marker above the folder does not take status elsewhere.
	above := t.TempDir()
	gittest.WriteFile(t, above, ".leankg/keep", "")
	parent := filepath.Join(above, "parent")
	const uses = "package x\n\nfunc Target() {}\n\nfunc Use() { Target() }\n"
	a := parentRepo(t, parent, "a", uses)
	parentRepo(t, parent, "b", uses)
	parentRepo(t, parent, "c", "package x\n\nfunc Other() {}\n")
	if err := cmdIndex(ctx, []string{"--no-embed", "--repos", parent}); err != nil {
		t.Fatal(err)
	}
	ask := func(args ...string) string {
		t.Helper()
		out, err := printed(t, func() error { return cmdQuery(ctx, append(args, "--project", parent)) })
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return out
	}
	has := func(out string, want ...string) {
		t.Helper()
		for _, w := range want {
			if !strings.Contains(out, w) {
				t.Errorf("missing %q in:\n%s", w, out)
			}
		}
	}
	out := ask("Target", "--action", "callers", "--compress")
	has(out, "== a\n", "\na/src/x.go:5 ", "\nb/src/x.go:5 ", "-- no result in: c\n", "-- 3 repositories below: complete\n")
	has(ask("Target"), "a/src/x.go:3 Target", "b/src/x.go:3 Target")
	has(ask("Nothing", "--action", "callers", "--compress"), "-- no result in: a, b, c\n", "complete\n")

	// A repository below that has no index is named with its command.
	parentRepo(t, parent, "d", uses)
	has(ask("Target", "--action", "callers", "--compress"),
		"-- not indexed: d (run: leankg index d)\n", "-- 4 repositories below: not verified\n")

	out, err := printed(t, func() error { return cmdStatus(ctx, []string{"--project", parent}) })
	if err != nil {
		t.Fatal(err)
	}
	has(out, `"repository": "a"`, `"repository": "d"`, `"not indexed"`)
	if strings.Contains(out, `"elements": 0`) {
		t.Errorf("status of the parent counts its own empty store:\n%s", out)
	}
	if err := os.RemoveAll(filepath.Join(parent, "d")); err != nil {
		t.Fatal(err)
	}

	// An uncommitted change leaves the answer open.
	gittest.WriteFile(t, a, "src/x.go", uses+"\nfunc Later() { Target() }\n")
	has(ask("Target", "--action", "callers", "--compress"), "-- 3 repositories below: not verified\n")

	// An indexed folder answers for itself only.
	if out := ask("Target", "--action", "callers", "--compress"); out == "" {
		t.Fatal("no answer")
	}
	own, err := printed(t, func() error {
		return cmdQuery(ctx, []string{"Target", "--action", "callers", "--compress", "--project", a})
	})
	if err != nil || strings.Contains(own, "==") || strings.Contains(own, "repositories below") {
		t.Errorf("%v\n%s", err, own)
	}
}
