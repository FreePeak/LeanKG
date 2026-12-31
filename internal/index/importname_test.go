package index

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/FreePeak/LeanKG/internal/store"
)

// A package is used under the name of its package clause, which need not be
// that of its folder or the end of its import path.
func TestGoImportNamedByPackageClause(t *testing.T) {
	st, dir := newCrossTree(t)
	putFiles(t, dir, map[string]string{
		"go.mod":         "module " + modPath + "\n",
		"p/v2/a.go":      "package other\n\ntype T struct{}\n\nfunc (T) Go() {}\n\nfunc Build() T { return T{} }\n\nconst C = 1\n",
		"p/v2/a_test.go": "package other_test\n",
		"go-foo/a.go":    "package foo\n\nfunc F() {}\n",
		"foo.v3/a.go":    "package three\n\nfunc F() {}\n",
		"foo-bar/a.go":   "package foobar\n\nfunc F() {}\n",
		"root.go":        "package thing\n\nfunc Root() {}\n",
		"plain/a.go":     "package plain\n\nfunc F() {}\n",
		"two/a.go":       "//go:build linux\n\npackage one\n\nfunc F() {}\n",
		"two/b.go":       "//go:build !linux\n\npackage deux\n\nfunc F() {}\n",
		"use/use.go": "package use\n\nimport (\n" +
			"\t\"" + modPath + "\"\n" +
			"\t\"" + modPath + "/p/v2\"\n" +
			"\t\"" + modPath + "/go-foo\"\n" +
			"\t\"" + modPath + "/foo.v3\"\n" +
			"\t\"" + modPath + "/foo-bar\"\n" +
			"\t\"" + modPath + "/plain\"\n" +
			"\t\"" + modPath + "/two\"\n)\n\n" +
			"func Use() {\n\tother.Build().Go()\n\tfoo.F()\n\tthree.F()\n\tfoobar.F()\n\tthing.Root()\n\tplain.F()\n\ttwo.F()\n\t_ = other.C\n}\n\n" +
			"func Sig(other.T) {}\n\ntype E struct{ other.T }\n\nvar V = other.Build\n",
		"hide/hide.go": "package hide\n\nimport \"" + modPath + "/p/v2\"\n\nvar _ other.T\n\nfunc Hide(other struct{ Build func() }) { other.Build() }\n",
	})
	indexTree(t, st, dir)
	want := []string{
		"p/v2/a.go::Build", "p/v2/a.go::T.Go", "go-foo/a.go::F", "foo.v3/a.go::F",
		"foo-bar/a.go::F", "root.go::Root", "plain/a.go::F",
	}
	got := targetsFrom(t, st, "use/use.go::Use", "calls")
	for _, w := range want {
		if !slices.Contains(got, w) {
			t.Errorf("Use has no calls edge to %s; calls %v", w, got)
		}
	}
	for _, e := range [][2]string{
		{"use/use.go::Use", "p/v2/a.go::C"}, {"use/use.go::Sig", "p/v2/a.go::T"},
		{"use/use.go::E", "p/v2/a.go::T"}, {"use/use.go::V", "p/v2/a.go::Build"},
	} {
		if !slices.Contains(targetsFrom(t, st, e[0], "references"), e[1]) {
			t.Errorf("%s has no references edge to %s", e[0], e[1])
		}
	}
	if _, ok := edgeTo(t, st, "hide/hide.go::Hide", "p/v2/a.go::Build", "calls"); ok {
		t.Error("a parameter named other hides the package; got a call edge")
	}
}

// An importer that did not change follows the package clause of what it imports.
func TestGoImportNameFollowsPackageClause(t *testing.T) {
	st, dir := newCrossTree(t)
	lib := func(pkg string) string { return "package " + pkg + "\n\nfunc Build() {}\n" }
	imp := func(pkg string) string {
		return "package " + pkg + "\n\nimport \"" + modPath + "/p/v2\"\n\nfunc Use() { other.Build() }\n"
	}
	putFiles(t, dir, map[string]string{"go.mod": "module " + modPath + "\n", "use/use.go": imp("use"), "p/v2/a.go": lib("v2x")})
	linked := func(st store.Backend) bool {
		_, ok := edgeTo(t, st, "use/use.go::Use", "p/v2/a.go::Build", "calls")
		return ok
	}
	step := func(name string, want bool) {
		t.Helper()
		indexTree(t, st, dir)
		if got := linked(st); got != want {
			t.Errorf("%s: edge = %v, want %v", name, got, want)
		}
	}
	step("clause not the name written", false)
	putFiles(t, dir, map[string]string{"p/v2/a.go": lib("other")})
	step("clause becomes the name", true)
	putFiles(t, dir, map[string]string{"p/v2/a.go": lib("v2x")})
	step("clause changes away", false)
	putFiles(t, dir, map[string]string{"p/v2/a.go": lib("other")})
	step("clause changes back", true)
	putFiles(t, dir, map[string]string{"p/v2/b.go": "//go:build windows\n\npackage win\n"})
	step("a file with a second name is added", false)
	if err := os.Remove(filepath.Join(dir, "p/v2/b.go")); err != nil {
		t.Fatal(err)
	}
	step("the file with the second name is deleted", true)
	putFiles(t, dir, map[string]string{"p/v2/c.go": "package other\n\nfunc More() {}\n"})
	step("a file is added", true)
	if err := os.RemoveAll(filepath.Join(dir, "p")); err != nil {
		t.Fatal(err)
	}
	step("folder goes", false)
	putFiles(t, dir, map[string]string{"p/v2/a.go": lib("other")})
	step("folder appears", true)
}
