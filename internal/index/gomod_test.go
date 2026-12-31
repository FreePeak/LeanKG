package index

import (
	"path"
	"slices"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/gitobj/gittest"
)

// TestParseGoModForms: the module line (quoted, with a comment), a single-line
// local replace, a block of replaces where a version-target replace and a target
// outside the root are dropped, and the directives that are not read.
func TestParseGoModForms(t *testing.T) {
	src := `module "example.com/m" // the root module
go 1.25

require (
	example.com/dep v1.2.3
)

replace example.com/shared v1.0.0 => ./shared

replace (
	example.com/gen => ./tools/gen
	example.com/fork => example.com/upstream v1.2.3
	example.com/escape => ../../../escape
)
`
	got := parseGoMod([]byte(src), "svc")
	want := goModules{
		{path: "example.com/m", dir: "svc"},
		{path: "example.com/shared", dir: "svc/shared", in: "svc", replaced: true},
		{path: "example.com/gen", dir: "svc/tools/gen", in: "svc", replaced: true},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("parseGoMod = %v, want %v", got, want)
	}
}

// TestGoModStdlibImportDoesNotLinkRepoDir: net/http names the standard library,
// so the repo's top-level http/ is not what it imports.
func TestGoModStdlibImportDoesNotLinkRepoDir(t *testing.T) {
	st := precisionTree(t, map[string]string{
		"go.mod":       "module example.com/m\n",
		"http/http.go": "package http\n\nfunc Get(u string) {}\n",
		"app/app.go":   "package app\n\nimport \"net/http\"\n\nfunc Run() {\n\thttp.Get(\"u\")\n}\n",
	})
	if _, ok := importEdge(t, st, "app", "http"); ok {
		t.Fatalf("net/http linked to the repo's http/ directory")
	}
	noEdgeTo(t, st, "app/app.go::Run", "http/http.go::Get")
}

// TestGoModExternalModuleSuffixDoesNotLink: github.com/acme/operator/api/v1 is
// another module's api/v1, not the repo's api/v1.
func TestGoModExternalModuleSuffixDoesNotLink(t *testing.T) {
	st := precisionTree(t, map[string]string{
		"go.mod":          "module example.com/m\n",
		"api/v1/types.go": "package v1\n\ntype Spec struct{}\n",
		"ctl/ctl.go":      "package ctl\n\nimport \"github.com/acme/operator/api/v1\"\n\nvar _ v1.Spec\n",
	})
	if _, ok := importEdge(t, st, "ctl", "api/v1"); ok {
		t.Fatalf("github.com/acme/operator/api/v1 linked to the repo's api/v1")
	}
}

// TestGoModForeignPathDoesNotLink: example.com/other/internal/store is not this
// module, though its trailing path is the repo's internal/store.
func TestGoModForeignPathDoesNotLink(t *testing.T) {
	st := precisionTree(t, map[string]string{
		"go.mod":                  "module example.com/m\n",
		"internal/store/store.go": "package store\n\nfunc Open() {}\n",
		"app/app.go":              "package app\n\nimport \"example.com/other/internal/store\"\n\nfunc Run() {\n\tstore.Open()\n}\n",
	})
	if _, ok := importEdge(t, st, "app", "internal/store"); ok {
		t.Fatalf("example.com/other/internal/store linked to the repo's internal/store")
	}
	noEdgeTo(t, st, "app/app.go::Run", "internal/store/store.go::Open")
}

// TestGoModModulePathDiffersFromDir: the module svc declares example.com/svc-core,
// so its package svc/store is imported under that path.
func TestGoModModulePathDiffersFromDir(t *testing.T) {
	st := precisionTree(t, map[string]string{
		"svc/go.mod":         "module example.com/svc-core\n",
		"svc/store/store.go": "package store\n\nfunc Open() {}\n",
		"cmd/app/main.go":    "package main\n\nimport \"example.com/svc-core/store\"\n\nfunc run() {\n\tstore.Open()\n}\n",
	})
	if _, ok := importEdge(t, st, "cmd/app", "svc/store"); !ok {
		t.Fatalf("import of example.com/svc-core/store has no imports edge to svc/store")
	}
	if _, ok := edgeTo(t, st, "cmd/app/main.go::run", "svc/store/store.go::Open", "calls"); !ok {
		t.Fatalf("call of store.Open has no edge to svc/store/store.go::Open")
	}
}

// TestGoModNestedModuleOwnsItsTree: tools is a nested module with its own path.
// The root module's path for tools/internal/store links nothing, because the
// nested module owns that directory, while the nested path and the root's
// internal/store do link.
func TestGoModNestedModuleOwnsItsTree(t *testing.T) {
	st := precisionTree(t, map[string]string{
		"go.mod":                        "module example.com/m\n",
		"tools/go.mod":                  "module example.com/tools\n",
		"internal/store/store.go":       "package store\n\nfunc Open() {}\n",
		"tools/internal/store/store.go": "package store\n\nfunc Open() {}\n",
		"app/root.go":                   "package app\n\nimport \"example.com/m/internal/store\"\n",
		"app/tools.go":                  "package app\n\nimport \"example.com/tools/internal/store\"\n",
		"lint/lint.go":                  "package lint\n\nimport \"example.com/m/tools/internal/store\"\n",
	})
	if got := importEnds(t, st, "app", true); !slices.Equal(got, []string{"internal/store", "tools/internal/store"}) {
		t.Fatalf("imports of app = %v, want the root's internal/store and the nested tools/internal/store", got)
	}
	if _, ok := importEdge(t, st, "lint", "tools/internal/store"); ok {
		t.Fatalf("root path example.com/m/tools/internal/store linked into the nested module's directory")
	}
}

// TestGoModNestedModuleInAFolderOfOneLetter: "b" is a longer way than ".", the
// folder of the root module, though both are one byte.
func TestGoModNestedModuleInAFolderOfOneLetter(t *testing.T) {
	st := precisionTree(t, map[string]string{
		"go.mod":     "module example.com/m\n",
		"b/go.mod":   "module example.com/beta\n",
		"b/bb/x.go":  "package bb\n\nfunc F() {}\n",
		"app/app.go": "package app\n\nimport \"example.com/beta/bb\"\n\nfunc run() {\n\tbb.F()\n}\n",
	})
	if _, ok := edgeTo(t, st, "app/app.go::run", "b/bb/x.go::F", "calls"); !ok {
		t.Fatalf("call of bb.F has no edge to b/bb/x.go::F")
	}
}

// TestGoModLocalReplaceMapsModule: a block replace maps example.com/shared to the
// local directory shared/, and the import links there.
func TestGoModLocalReplaceMapsModule(t *testing.T) {
	st := precisionTree(t, map[string]string{
		"go.mod":           "module example.com/m\n\nreplace (\n\texample.com/shared v1.0.0 => ./shared\n)\n",
		"shared/shared.go": "package shared\n\nfunc Name() string { return \"s\" }\n",
		"app/app.go":       "package app\n\nimport \"example.com/shared\"\n\nvar _ = shared.Name\n",
	})
	if _, ok := importEdge(t, st, "app", "shared"); !ok {
		t.Fatalf("import of the replaced module has no imports edge to shared/")
	}
}

// TestGoModNoGoModKeepsSuffixFallback: with no go.mod under the run, imports
// resolve by longest suffix, as they did before module boundaries.
func TestGoModNoGoModKeepsSuffixFallback(t *testing.T) {
	st := precisionTree(t, map[string]string{
		"internal/store/store.go": "package store\n\nfunc Open() {}\n",
		"app/app.go":              "package app\n\nimport \"example.com/other/internal/store\"\n\nfunc Run() {\n\tstore.Open()\n}\n",
	})
	if _, ok := importEdge(t, st, "app", "internal/store"); !ok {
		t.Fatalf("no go.mod: suffix fallback no longer links internal/store")
	}
}

// TestGoModReadFromHEADInGitSnapshot: in git-snapshot mode the go.mod is read
// from its HEAD blob, so the stdlib import does not link the repo's http/.
func TestGoModReadFromHEADInGitSnapshot(t *testing.T) {
	gittest.SkipWithoutGit(t)
	root := t.TempDir()
	gittest.Git(t, root, "init", "-q")
	gittest.WriteFile(t, root, "go.mod", "module example.com/m\n")
	gittest.WriteFile(t, root, "http/http.go", "package http\n\nfunc Get(u string) {}\n")
	gittest.WriteFile(t, root, "app/app.go", "package app\n\nimport \"net/http\"\n\nfunc Run() {\n\thttp.Get(\"u\")\n}\n")
	gittest.Git(t, root, "add", "-A")
	gittest.Git(t, root, "commit", "-q", "-m", "fixture")

	st := gitIndexStore(t)
	gitIndexRun(t, st, root)
	if _, ok := importEdge(t, st, "app", "http"); ok {
		t.Fatalf("git snapshot: net/http linked to the repo's http/ directory")
	}
}

// dirsOf is what ImportDirs gives for imp written in a file of from, over the Go
// directories of files.
func dirsOf(t *testing.T, files map[string]string, imp, from string) []string {
	t.Helper()
	root, dirs := t.TempDir(), map[string]bool{}
	putFiles(t, root, files)
	for f := range files {
		if strings.HasSuffix(f, ".go") {
			dirs[path.Dir(f)] = true
		}
	}
	resolve, err := ImportDirs(root, dirs)
	if err != nil {
		t.Fatal(err)
	}
	return resolve(imp, from)
}

// TestGoModReplaceTargetIsNoModuleBoundary: a testdata go.mod replaces sdk by
// sdk/go, a directory of sdk; sdk/go stays of sdk for every other file.
func TestGoModReplaceTargetIsNoModuleBoundary(t *testing.T) {
	st := precisionTree(t, map[string]string{
		"sdk/go.mod":          "module example.com/sdk\n",
		"sdk/go/base/base.go": "package base\n\nfunc Open() {}\n",
		"app/go.mod":          "module example.com/app\n",
		"app/main.go":         "package main\n\nimport \"example.com/sdk/go/base\"\n\nfunc main() { base.Open() }\n",
		"other/go.mod":        "module example.com/other\n\nreplace example.com/sdk => ../sdk/go\n",
		"other/main.go":       "package main\n\nimport \"example.com/sdk/base\"\n\nfunc main() { base.Open() }\n",
	})
	for _, src := range []string{"app/main.go::main", "other/main.go::main"} {
		if _, ok := edgeTo(t, st, src, "sdk/go/base/base.go::Open", "calls"); !ok {
			t.Errorf("%s has no calls edge to base.Open", src)
		}
	}
}

// TestGoModCandidates: what an import may name, by the go.mod files around.
func TestGoModCandidates(t *testing.T) {
	const lib = "example.com/lib"
	mainReplaces := map[string]string{
		"go.mod":                     "module example.com/app\n\nreplace (\n\texample.com/b => ./bee\n\texample.com/lib => ./third_party/lib\n)\n",
		"main.go":                    "package main\n",
		"bee/go.mod":                 "module example.com/b\n",
		"bee/b.go":                   "package b\n",
		"third_party/lib/a.go":       "package lib\n",
		"third_party/lib/go.mod":     "module example.com/fork\n",
		"third_party/lib/cmd/go.mod": "module example.com/cmd\n\nreplace example.com/lib => ../\n",
		"third_party/lib/cmd/m.go":   "package main\n",
		"one/go.mod":                 "module example.com/one\n\nreplace example.com/lib => ./\n",
		"one/o.go":                   "package lib\n",
	}
	// A testdata replace takes a real path, and one gives the only candidate of
	// its path. A module line there stays a candidate: a workspace may use it.
	testdata := map[string]string{
		"sdk/go.mod":                     "module example.com/sdk\n",
		"sdk/go/base/base.go":            "package base\n",
		"tools/go.mod":                   "module example.com/tools\n",
		"tools/t.go":                     "package tools\n",
		"sdk/testdata/x/go.mod":          "module example.com/x\n\nreplace example.com/sdk => ../..\n\nreplace example.com/y => ../../go\n",
		"sdk/testdata/x/x.go":            "package x\n",
		"sdk/testdata/copy/go.mod":       "module example.com/sdk\n",
		"sdk/testdata/copy/go/base/b.go": "package base\n",
		"_tools/go.mod":                  "module example.com/helper\n",
		"_tools/h.go":                    "package helper\n",
		// go.work is not read: a replace of a version nobody requires stays without effect.
		"go.work": "use ./tools\n\nreplace example.com/sdk v0.0.1 => ./sdk/testdata/copy\n",
	}
	workspace := map[string]string{
		"go.work":    "use (\n\t./app\n\t./_lib\n)\n",
		"app/go.mod": "module example.com/app\n", "app/m.go": "package main\n",
		"_lib/go.mod": "module example.com/lib\n\nreplace example.com/dep => ./fork\n", "_lib/fork/f.go": "package dep\n",
		"dep/go.mod": "module example.com/dep\n", "dep/d.go": "package dep\n", "_lib/l.go": "package lib\n",
		"oldlib/go.mod": "module example.com/lib\n", "oldlib/l.go": "package lib\n",
	}
	// Only ex builds the outside module from this repository.
	upstream := map[string]string{
		"go.mod": "module example.com/fork\n", "semver/s.go": "package semver\n",
		"ex/go.mod": "module example.com/ex\n\nreplace example.org/mod => ..\n", "ex/e.go": "package ex\n",
		"bench/go.mod": "module example.com/bench\n", "bench/b.go": "package bench\n",
	}
	for _, c := range []struct {
		files     map[string]string
		imp, from string
		want      []string
	}{
		{mainReplaces, lib, "bee", []string{"third_party/lib", "one"}},
		{mainReplaces, lib, "third_party/lib/cmd", []string{"third_party/lib"}},
		{mainReplaces, lib, "one", []string{"one"}},
		{testdata, "example.com/sdk/go/base", "tools", []string{"sdk/go/base", "sdk/testdata/copy/go/base"}},
		{testdata, "example.com/sdk/go/base", "sdk/go/base", []string{"sdk/go/base"}},
		{testdata, "example.com/y/base", "tools", []string{"sdk/go/base"}},
		{testdata, "example.com/helper", "tools", []string{"_tools"}},
		{workspace, lib, "app", []string{"_lib", "oldlib"}},
		{workspace, "example.com/dep", "app", []string{"_lib/fork", "dep"}},
		{upstream, "example.org/mod/semver", "bench", nil},
	} {
		got := dirsOf(t, c.files, c.imp, c.from)
		slices.Sort(got)
		slices.Sort(c.want)
		if !slices.Equal(got, c.want) {
			t.Errorf("%s from %s = %v, want %v", c.imp, c.from, got, c.want)
		}
	}
}
