package core_test

import (
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/core"
)

// A row from a file that not every build takes says which builds do, by the
// //go:build line, the file name or both; no other row is marked.
func TestRowsSayTheirBuildConstraint(t *testing.T) {
	e := typedFields(indexed(t, map[string]string{
		"go.mod":              "module example.com/m\n\ngo 1.22\n",
		"a/a.go":              "package a\n\ntype Store interface{ Get() }\n\nfunc Target() {}\n\nfunc Run() { Hidden() }\n",
		"a/h.go":              "//go:build !linux\n\npackage a\n\nfunc Hidden() {}\n\ntype Disk struct{}\n\nfunc (Disk) Get() {}\n",
		"a/w_windows.go":      "package a\n\nfunc Win() { Target() }\n",
		"a/l_linux_amd64.go":  "//go:build linux\n\npackage a\n\nfunc Lin() { Target() }\n",
		"a/u_arm64.go":        "// Copyright.\n\n//go:build unix || plan9\n\npackage a\n\nfunc Arm() { Target() }\n",
		"a/p.go":              "package a\n\nfunc Plain() { Target() }\n",
		"a/z.go":              "//go:build !aix && !illumos && !js && !zos && !wasip1 && !plan9\n\npackage a\n\nfunc Long() { Target() }\n",
		"a/p_test.go":         "package a\n\nfunc helper() { Target() }\n",
		"a/w_windows_test.go": "package a\n\nfunc winHelper() { Target() }\n",
		"a/c.go":              "package a\n\ntype Conf struct{ Name string }\n",
		// What Go builds: a rule inside a comment is none, a name is cut at its
		// first dot, and no build takes a file that starts with "_".
		"a/blk.go":        "/*\n//go:build windows\n*/\n\npackage a\n\nfunc Blk() { Target() }\n",
		"a/x.pb_linux.go": "package a\n\nfunc Dot() { Target() }\n",
		"a/_linux.go":     "package a\n\nfunc Under() { Target() }\n",
		"a/r.go":          "//go:build !plan9\n\npackage a\n\nfunc Read(c Conf) string { return c.Name }\n",
	}))
	for _, c := range []struct {
		action, query string
		want          []string
	}{
		{"callers", "Target", []string{
			"a/w_windows.go:3 Win calls d1 [windows] |", "a/l_linux_amd64.go:5 Lin calls d1 [amd64 && linux] |",
			"a/u_arm64.go:7 Arm calls d1 [arm64 && (unix || plan9)] |", "a/w_windows_test.go:3 winHelper calls d1 [windows] |",
			"a/p.go:3 Plain calls d1 |", "a/p_test.go:3 helper calls d1 |",
			"a/blk.go:7 Blk calls d1 |", "a/x.pb_linux.go:3 Dot calls d1 |", "a/_linux.go:3 Under calls d1 [ignore] |",
			// A long one is cut.
			"a/z.go:5 Long calls d1 [!aix && !illumos && !js && !zos && !wasip1 &&...] |",
		}},
		{"impact", "Target", []string{"Win", "[windows]", "[amd64 && linux]"}},
		{"implementers", "Store", []string{"[!linux]"}},
		{"callees", "Run", []string{"[!linux]"}},
		// A field: its rows come from the files themselves, those the type
		// checker of this platform loads.
		{"callers", "Conf.Name", []string{"a/r.go:5 Read reads d1 [!plan9] |"}},
	} {
		text := compactText(t, e, core.QueryRequest{Action: c.action, Query: c.query})
		for _, want := range c.want {
			if !strings.Contains(text, want) {
				t.Errorf("%s %s: no %q in\n%s", c.action, c.query, want, text)
			}
		}
	}
}
