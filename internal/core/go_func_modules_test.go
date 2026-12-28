package core_test

import (
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/core"
)

// A call through an import names a function by the path go.mod gives its
// package, which the directory need not end.
func TestGoFuncCallersModulePath(t *testing.T) {
	const root = "module x\n\ngo 1.22\n"
	const lib = "package lib\n\nfunc Make() {}\n"
	use := func(spec string) string { return "package use\n\nimport \"" + spec + "\"\n\nvar _ = lib.Make\n" }
	for name, c := range map[string]struct {
		files  map[string]string
		target string
	}{
		"root package":                 {map[string]string{"go.mod": "module example.com/lib\n", "t.go": lib, "use/u.go": use("example.com/lib")}, "t.go"},
		"root package of another name": {map[string]string{"go.mod": root, "t.go": lib, "use/u.go": use("x")}, "t.go"},
		"nested module": {map[string]string{"go.mod": root, "lib/go.mod": "module example.com/other\n",
			"lib/t.go": lib, "use/u.go": use("example.com/other")}, "lib/t.go"},
		"standard library": {map[string]string{"src/go.mod": "module std\n", "src/go/lib/t.go": lib, "src/use/u.go": use("go/lib")}, "src/go/lib/t.go"},
	} {
		t.Run(name, func(t *testing.T) {
			e := indexed(t, c.files)
			text := compactText(t, e, core.QueryRequest{Action: "callers", Query: c.target + "::Make"})
			if strings.Contains(text, ", complete;") || !strings.Contains(text, "u.go:5") {
				t.Errorf("want the use listed as possible:\n%s", text)
			}
		})
	}
	t.Run("no go.mod", func(t *testing.T) {
		e := indexed(t, map[string]string{"t.go": lib, "v.go": "package lib\n"})
		if text := compactText(t, e, core.QueryRequest{Action: "callers", Query: "t.go::Make"}); strings.Contains(text, ", complete;") {
			t.Errorf("the module path is not known:\n%s", text)
		}
	})
}
