package core_test

import (
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/core"
)

// A file that cannot name the target does not take "complete" away: one that no
// build takes together with it, or a broken one that does not import it.
func TestGoFilesThatCannotNameTheTarget(t *testing.T) {
	const use = "\n\nimport \"example.com/m/lib\"\n\nvar _ lib.Mode\n\nfunc F(s lib.Shape) { s.Area(); lib.Fprint() }\n"
	e := indexed(t, map[string]string{
		"go.mod":                              "module example.com/m\n",
		"lib/t_linux.go":                      "package lib\n\ntype Mode int\n\ntype Shape struct{}\n\nfunc (s Shape) Area() {}\n\nfunc Fprint() {}\n",
		"other/o_windows.go":                  "package other" + use,
		"syntax/testdata/broken.go":           "package p\n\nfunc F( {\n\tvar _ Mode\n",
		"vendor/example.com/v/use_windows.go": "package v" + use,
	})
	for _, c := range []struct{ action, target string }{
		{"callers", "Mode"}, {"callers", "Fprint"}, {"impact", "Mode"}, {"callers", "Shape.Area"},
	} {
		text := compactText(t, e, core.QueryRequest{Action: c.action, Query: "lib/t_linux.go::" + c.target})
		if !strings.Contains(text, ", complete;") {
			t.Errorf("%s %s:\n%s", c.action, c.target, text)
		}
	}
	// One that imports the package may name it, broken or not.
	e = indexed(t, map[string]string{
		"go.mod":      "module example.com/m\n",
		"lib/t.go":    "package lib\n\ntype Mode int\n",
		"bad/bad.go":  "package bad\n\nimport \"example.com/m/lib\"\n\nfunc F( { lib.Mode }\n",
		"bad2/bad.go": "package bad\n\nimport (\n\t\"example.com/m/lib\"\n\t???\n)\n",
	})
	if text := compactText(t, e, core.QueryRequest{Action: "callers", Query: "lib/t.go::Mode"}); strings.Contains(text, ", complete;") {
		t.Errorf("broken importers:\n%s", text)
	}
}
