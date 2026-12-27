package main

import (
	"strings"
	"testing"
)

// An answer takes no caller, edge or unresolved, from another program or from a
// file that cannot be built with the target, and says when a name has one
// declaration a platform.
func TestCallersStayInTheProgramAndTheBuild(t *testing.T) {
	dir := writeFiles(t, map[string]string{
		"go.mod":           "module ex\n",
		"test/a.go":        "package main\n\nfunc f() {}\n\nfunc main() { f() }\n",
		"test/b.go":        "package main\n\nfunc f() {}\n\nfunc main() { f() }\n",
		"sys/sys_js.go":    "package sys\n\nfunc Getgid() int { return 0 }\n",
		"sys/sys_linux.go": "package sys\n\nfunc Getgid() int { return 1 }\n",
		"use/use_linux.go": "package use\n\nimport \"ex/sys\"\n\nfunc Use() { sys.Getgid() }\n",
	})
	if _, stderr, code := runCLI(t, "index", dir, "--no-embed"); code != 0 {
		t.Fatalf("index exit %d: %s", code, stderr)
	}
	out := queryOK(t, dir, "test/a.go::f", "--action", "callers", "--compress")
	if strings.Contains(out, "b.go") || !strings.Contains(out, ": 1 (1 in tests), complete") {
		t.Fatalf("another program calls f: %q", out)
	}
	out = queryOK(t, dir, "sys/sys_js.go::Getgid", "--action", "callers", "--compress")
	if strings.Contains(out, "use_linux") || !strings.Contains(out, "one of 2 build variants") {
		t.Fatalf("a linux file calls the js declaration: %q", out)
	}
	out = queryOK(t, dir, "sys/sys_linux.go::Getgid", "--action", "callers", "--compress")
	if !strings.Contains(out, "use/use_linux.go:5 Use calls") {
		t.Fatalf("the linux caller is lost: %q", out)
	}
}
