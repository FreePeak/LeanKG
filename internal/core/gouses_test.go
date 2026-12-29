package core

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"reflect"
	"testing"

	"github.com/FreePeak/LeanKG/internal/gitobj/gittest"
)

const pingSeed = "a/a.go::T.Ping"

func writePingTree(t *testing.T, dir string) {
	t.Helper()
	gittest.WriteFile(t, dir, "a/a.go", `package a

type Pinger interface{ Ping() }

type T struct{}

func (T) Ping() {}

type W struct{ *T }

func Use(p Pinger) { p.Ping() }
`)
	for i := range 12 {
		gittest.WriteFile(t, dir, fmt.Sprintf("b/b%02d.go", i), fmt.Sprintf("package b\n\nfunc F%d() { unknown().Ping() }\n", i))
	}
	gittest.WriteFile(t, dir, "c/c.go", "package c\n\nfunc Quiet() {}\n")
}

func pingCallers(t *testing.T, e *Engine) Relations {
	t.Helper()
	res, err := e.Relations(context.Background(), "callers", pingSeed, 0, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// sameWithoutUses empties the stored uses, as in a store indexed before them,
// and requires the same answers from the sources alone.
func sameWithoutUses(t *testing.T, e *Engine) {
	t.Helper()
	answers := func() []Relations {
		var out []Relations
		for _, symbol := range []string{pingSeed, "a/a.go::Pinger", "a/a.go::Pinger.Ping"} {
			res, err := e.Relations(context.Background(), "callers", symbol, 0, 0, "")
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, res)
		}
		return out
	}
	with := answers()
	db, err := sql.Open("sqlite", "file:"+e.st.Path()+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if res, err := db.Exec(`UPDATE rel_file SET hash = NULL WHERE hash IS NOT NULL`); err != nil {
		t.Fatal(err)
	} else if n, _ := res.RowsAffected(); n == 0 {
		t.Fatal("the index stored no uses")
	}
	if without := answers(); !reflect.DeepEqual(with, without) {
		t.Fatalf("answers differ\nstored uses: %+v\nsources:     %+v", with, without)
	}
}

// A callers query takes the unresolved sites from the index: it reads no file
// that holds no listed row, and sees a file changed since.
func TestCallersReadOnlyListedFiles(t *testing.T) {
	dir := t.TempDir()
	writePingTree(t, dir)
	e := indexedEngine(t, dir)
	quiet := dir + "/c/c.go"
	if err := os.Chmod(quiet, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := os.ReadFile(quiet); err == nil {
		t.Skip("running with access to unreadable files")
	}
	// A limit of one row holds no list of 12: none of them is near, so none is
	// listed and no file is read for its line.
	res, err := e.Relations(context.Background(), "callers", pingSeed, 0, 1, "")
	if err != nil {
		t.Fatal(err)
	}
	if res.PossibleTotal != 12 || res.Unverified || len(res.Possible) != 0 || res.PossibleFar != 12 {
		t.Fatalf("possible = %d of %d listed, unverified %v; want 12 sites from the index", len(res.Possible), res.PossibleTotal, res.Unverified)
	}
	if err := os.Chmod(quiet, 0o644); err != nil {
		t.Fatal(err)
	}
	sameWithoutUses(t, e)

	e = indexedEngine(t, dir)
	gittest.WriteFile(t, dir, "c/c.go", "package c\n\nfunc Quiet() { unknown().Ping() }\n")
	if res := pingCallers(t, e); res.PossibleTotal != 13 {
		t.Fatalf("possible = %d after an edit; want 13", res.PossibleTotal)
	}
}

// The unqualified uses of a predeclared name are not stored, so a function that
// shadows one is answered from the sources.
func TestCallersOfAShadowingFunction(t *testing.T) {
	dir := t.TempDir()
	gittest.WriteFile(t, dir, "a/a.go", "package a\n\nfunc max(int) int { return 0 }\n")
	gittest.WriteFile(t, dir, "a/b.go", "package a\n\nvar _ = max\n")
	e := indexedEngine(t, dir)
	res, err := e.Relations(context.Background(), "callers", "a/a.go::max", 0, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	if res.Total+res.PossibleTotal != 1 {
		t.Fatalf("callers = %d and %d possible; want the one use", res.Total, res.PossibleTotal)
	}
}

// A store behind HEAD, or with uncommitted changes, reads the files that differ.
func TestCallersSeeFilesChangedSinceTheIndex(t *testing.T) {
	gittest.SkipWithoutGit(t)
	dir := t.TempDir()
	gittest.Git(t, dir, "init")
	writePingTree(t, dir)
	gittest.Git(t, dir, "add", ".")
	gittest.Git(t, dir, "commit", "-m", "first")
	e := indexedEngine(t, dir)
	e.worktree.ttl = 0
	if res := pingCallers(t, e); res.PossibleTotal != 12 || res.Unverified {
		t.Fatalf("clean tree: possible = %d, unverified %v; want 12", res.PossibleTotal, res.Unverified)
	}
	sameWithoutUses(t, e)

	e = indexedEngine(t, dir)
	e.worktree.ttl = 0
	gittest.WriteFile(t, dir, "c/c.go", "package c\n\nfunc Quiet() { unknown().Ping() }\n")
	if res := pingCallers(t, e); res.PossibleTotal != 13 {
		t.Fatalf("uncommitted change: possible = %d; want 13", res.PossibleTotal)
	}
	gittest.Git(t, dir, "commit", "-am", "second")
	if res := pingCallers(t, e); res.PossibleTotal != 13 {
		t.Fatalf("index behind HEAD: possible = %d; want 13", res.PossibleTotal)
	}
}
