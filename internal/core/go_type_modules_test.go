package core_test

import (
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/core"
)

// An import path comes from go.mod, not from the directory: every way a file can
// name the package keeps its use listed or possible, and with no module path the
// answer is not complete.
func TestGoTypeUsesModulePath(t *testing.T) {
	const root = "module x\n\ngo 1.22\n"
	const lib = "package lib\n\ntype Shape struct{}\n"
	use := func(spec string) string { return "package use\n\nimport l \"" + spec + "\"\n\nvar _ l.Shape\n" }
	for name, c := range map[string]struct {
		files       map[string]string
		target, use string
	}{
		"nested module": {map[string]string{"go.mod": root, "tools/gen/go.mod": "module example.com/other\n",
			"tools/gen/lib/t.go": lib, "use/u.go": use("example.com/other/lib")}, "tools/gen/lib/t.go", "use/u.go:5"},
		"module root with a major version": {map[string]string{"go.mod": root, "sdk/go.mod": "module example.com/kit/v2\n",
			"sdk/t.go": lib, "use/u.go": use("example.com/kit/v2")}, "sdk/t.go", "use/u.go:5"},
		"replace": {map[string]string{"go.mod": root + "\nreplace example.com/old => ./pkg/lib\n",
			"pkg/lib/t.go": lib, "use/u.go": use("example.com/old")}, "pkg/lib/t.go", "use/u.go:5"},
		"workspace replace": {map[string]string{"go.work": "go 1.22\n\nuse .\n\nreplace example.com/old => ./pkg\n", "go.mod": root,
			"pkg/lib/t.go": lib, "use/u.go": use("example.com/old/lib")}, "pkg/lib/t.go", "use/u.go:5"},
	} {
		t.Run(name, func(t *testing.T) {
			e := indexed(t, c.files)
			text := compactText(t, e, core.QueryRequest{Action: "callers", Query: c.target + "::Shape"})
			if !strings.Contains(text, c.use) {
				t.Errorf("want %s:\n%s", c.use, text)
			}
		})
	}
	t.Run("no go.mod", func(t *testing.T) {
		e := indexed(t, map[string]string{"lib/t.go": lib, "lib/v.go": "package lib\n"})
		if text := compactText(t, e, core.QueryRequest{Action: "callers", Query: "lib/t.go::Shape"}); strings.Contains(text, ", complete;") {
			t.Errorf("the module path is not known:\n%s", text)
		}
	})
}
