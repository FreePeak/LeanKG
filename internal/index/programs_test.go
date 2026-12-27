package index

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/FreePeak/LeanKG/internal/store"
)

// callersIn is the sources of the call edges into qn.
func callersIn(t *testing.T, st store.Backend, qn string) []string {
	t.Helper()
	in, err := st.Incoming(context.Background(), qn)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, r := range in {
		if r.RelType == "calls" {
			out = append(out, r.Source)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// Files of one directory that cannot be one package are programs of their own:
// their names link only inside the file.
func TestSeparateProgramsLinkOnlyInsideTheFile(t *testing.T) {
	files := map[string]string{
		"go.mod":      "module ex\n",
		"test/a.go":   "package main\n\ntype T struct{}\n\nfunc (T) Run() {}\n\nfunc f() {}\n\nfunc use(t T) { t.Run() }\n\nfunc main() { f() }\n",
		"test/b.go":   "package main\n\ntype T struct{}\n\nfunc (T) Run() {}\n\nfunc f() {}\n\nfunc other(t T) { t.Run() }\n\nfunc main() { _ = make(chan int); f() }\n",
		"test/c.go":   "package main\n\nvar make = 21\n\nfunc main() {}\n",
		"lib/lib.go":  "package lib\n\nfunc Used() {}\n\nfunc In() { Used() }\n",
		"lib/more.go": "package lib\n\nfunc Also() { Used() }\n",
		"lib/gen.go":  "//go:build ignore\n\npackage lib\n\nfunc Gen() { Used() }\n",
	}
	dir := writeTree(t, files)
	st := newParityStore(t)
	index(t, st, dir)
	check := func() {
		t.Helper()
		for qn, want := range map[string][]string{
			"test/a.go::f":     {"test/a.go::main"},
			"test/b.go::f":     {"test/b.go::main"},
			"test/a.go::T.Run": {"test/a.go::use"},
			"test/b.go::T.Run": {"test/b.go::other"},
			"test/c.go::make":  nil,
			"lib/lib.go::Used": {"lib/lib.go::In", "lib/more.go::Also"},
		} {
			if got := callersIn(t, st, qn); !slices.Equal(got, want) {
				t.Errorf("callers of %s = %v, want %v", qn, got, want)
			}
		}
	}
	check()
	// An incremental run keeps them apart.
	writeInto(t, dir, "lib/more.go", "package lib\n\n// changed\nfunc Also() { Used() }\n")
	writeInto(t, dir, "test/b.go", files["test/b.go"]+"\n// changed\n")
	index(t, st, dir)
	check()
}

// A caller whose build constraints never hold together with the callee's file
// is not a caller; one declaration a platform makes a generic call real for each.
func TestBuildConstraintsSeparateCallers(t *testing.T) {
	dir := writeTree(t, map[string]string{
		"go.mod":            "module ex\n",
		"sys/sys_js.go":     "package sys\n\ntype E int\n\nfunc (E) Code() {}\n\nfunc Getgid() int { return 0 }\n",
		"sys/sys_linux.go":  "package sys\n\ntype E int\n\nfunc (E) Code() {}\n\nfunc Getgid() int { return 1 }\n",
		"sys/other.go":      "//go:build windows || plan9\n\npackage sys\n\nfunc Getgid() int { return 2 }\n",
		"sys/generic.go":    "package sys\n\nfunc Both() { Getgid() }\n",
		"sys/own_linux.go":  "package sys\n\nfunc Own(e E) { Getgid(); e.Code() }\n",
		"sys/help_test.go":  "package sys\n\nfunc helper() {}\n",
		"sys/plain.go":      "package sys\n\nfunc Plain() { helper() }\n",
		"use/use_linux.go":  "package use\n\nimport \"ex/sys\"\n\nfunc Use() { sys.Getgid() }\n",
		"use/unix_thing.go": "//go:build unix && !linux\n\npackage use\n\nimport \"ex/sys\"\n\nfunc Unix() { sys.Getgid() }\n",
	})
	st := newParityStore(t)
	index(t, st, dir)
	for qn, want := range map[string][]string{
		"sys/sys_js.go::Getgid":    {"sys/generic.go::Both"},
		"sys/sys_linux.go::Getgid": {"sys/generic.go::Both", "sys/own_linux.go::Own", "use/use_linux.go::Use"},
		"sys/other.go::Getgid":     {"sys/generic.go::Both"},
		"sys/sys_js.go::E.Code":    nil,
		"sys/sys_linux.go::E.Code": {"sys/own_linux.go::Own"},
		"sys/help_test.go::helper": nil,
	} {
		if got := callersIn(t, st, qn); !slices.Equal(got, want) {
			t.Errorf("callers of %s = %v, want %v", qn, got, want)
		}
	}
}

// A conversion names a type; it calls nothing.
func TestConversionIsNoCall(t *testing.T) {
	dir := writeTree(t, map[string]string{
		"go.mod": "module ex\n",
		"a/a.go": "package a\n\ntype ID int\n\nfunc Conv() { _ = ID(1) }\n",
		"b/b.go": "package b\n\nimport \"ex/a\"\n\nfunc Conv() { _ = a.ID(1) }\n",
	})
	st := newParityStore(t)
	index(t, st, dir)
	if got := callersIn(t, st, "a/a.go::ID"); got != nil {
		t.Fatalf("calls of a type = %v", got)
	}
	in, err := st.Incoming(context.Background(), "a/a.go::ID")
	if err != nil || len(in) < 2 {
		t.Fatalf("the type is still referenced: %v %v", in, err)
	}
}

func writeInto(t *testing.T, dir, rel, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(rel)), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// Git tracks source, so a tracked directory named build or dist holds it: only
// JavaScript there is build output.
func TestTrackedBuildDirectoriesHoldSource(t *testing.T) {
	for path, want := range map[string]bool{
		"src/go/build/read.go":  true,
		"src/cmd/dist/main.go":  true,
		"build/lib/task.ts":     true,
		"web/dist/index.js":     false,
		"web/dist/index.d.ts":   false,
		"build/app.min.css":     false,
		"web/node_modules/a.go": false,
		"vendor/x/y.go":         false,
		"target/debug/main.go":  false,
	} {
		if got := Indexable(path, 10); got != want {
			t.Errorf("Indexable(%q) = %v, want %v", path, got, want)
		}
	}
}
