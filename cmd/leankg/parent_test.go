package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/gitobj/gittest"
	"github.com/FreePeak/LeanKG/internal/store"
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
	// A search lists its best hits, so its total claims no state.
	found := ask("Target")
	has(found, "a/src/x.go:3 Target", "b/src/x.go:3 Target", "-- 3 repositories below; index fresh\n")
	has(ask("Target", "--kind", "impact"), "== a\n", "a/src/x.go:5 ", "-- 3 repositories below: ")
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

	// An index of another LeanKG version is named with the command that
	// rebuilds it from the parent folder.
	version := func(set func(string) string) {
		t.Helper()
		st, err := openStore(ctx, filepath.Join(parent, "b"), "", store.RW)
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()
		cur, _, err := st.KVGet(ctx, "index", "extractor_version")
		if err == nil {
			err = st.KVSet(ctx, "index", "extractor_version", set(cur))
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	var built string
	version(func(cur string) string { built = cur; return "0" })
	const rebuild = "index built by another LeanKG version, run: leankg index b"
	out = ask("Target", "--action", "callers", "--compress")
	has(out, rebuild, "-- 3 repositories below: not verified\n")
	has(ask("Nothing", "--action", "callers", "--compress"), "-- no result in: a, c\n", "-- no result in: b; "+rebuild+"\n")
	out, err = printed(t, func() error { return cmdStatus(ctx, []string{"--project", parent}) })
	if err != nil {
		t.Fatal(err)
	}
	has(out, rebuild)
	version(func(string) string { return built })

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

// A server or a session hook started in the parent folder leaves it alone: no
// index of the folder itself and nothing written into it.
func TestTheParentFolderIsNeverIndexedOrWrittenByItself(t *testing.T) {
	needCLI(t)
	gittest.SkipWithoutGit(t)
	isolateIndex(t)
	t.Setenv("HOME", t.TempDir())
	// The default store layout; the project layout puts the store in the folder.
	t.Setenv("LEANKG_STORE_LAYOUT", "")
	ctx := context.Background()
	parent := t.TempDir()
	parentRepo(t, parent, "a", "package x\n\nfunc Target() {}\n")
	written := func() []string {
		t.Helper()
		entries, err := os.ReadDir(parent)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		return names
	}

	serve := exec.Command(cliBin, "serve", "--stdio", "--memory")
	serve.Dir = parent
	serve.Stdin = strings.NewReader("")
	if out, err := serve.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if names := written(); len(names) != 1 {
		t.Errorf("serve wrote into the parent folder: %v", names)
	}

	// A .leankg folder an earlier run left must not start an index of it.
	gittest.WriteFile(t, parent, ".leankg/keep", "")
	held := func() bool {
		st, err := openStore(ctx, parent, "", store.RO)
		if err != nil {
			return false
		}
		defer st.Close()
		ok, err := store.HoldsIndex(ctx, st)
		return err == nil && ok
	}
	maybeAutoIndexOnStart(ctx, parent, false, nil)
	if held() {
		t.Error("the automatic index took the parent folder for a project")
	}
	if err := cmdIndex(ctx, []string{"--hook", "--no-embed", parent}); err != nil || held() {
		t.Errorf("the session hook indexed the parent folder: %v", err)
	}
}
