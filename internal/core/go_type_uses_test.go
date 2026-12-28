package core_test

import (
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/core"
)

// Every Go line that can name a type is either a listed use or a possible one:
// with none open the answer is complete.
func TestGoTypeUsesState(t *testing.T) {
	const mod = "module x\n\ngo 1.22\n"
	lib := "package lib\n\ntype Shape struct{ next *Shape }\ntype Lone struct{}\n\nfunc (s *Shape) Area() {}\n"
	e := indexed(t, map[string]string{
		"go.mod":     mod,
		"lib/t.go":   lib,
		"use/u.go":   "package use\n\nimport \"x/lib\"\n\nvar A lib.Shape\n\nfunc F(s lib.Shape) {}\n",
		"other/o.go": "package other\n\ntype Shape int\n\nvar B Shape\n\nfunc G(Lone int) { _ = Lone }\n",
	})
	text := compactText(t, e, core.QueryRequest{Action: "callers", Query: "lib/t.go::Shape"})
	if !strings.Contains(text, ", complete;") || !strings.Contains(text, "use/u.go:5") || !strings.Contains(text, "use/u.go:7") {
		t.Errorf("every use is bound, want complete:\n%s", text)
	}
	text = compactText(t, e, core.QueryRequest{Action: "callers", Query: "lib/t.go::Lone"})
	if !strings.Contains(text, "0, complete;") {
		t.Errorf("an unused type:\n%s", text)
	}
	// A use that no symbol holds has no edge: it is possible, never dropped.
	for name, use := range map[string]string{
		"blank variable": "package use\n\nimport \"x/lib\"\n\nvar _ = any(1).(lib.Shape)\n",
		"renamed import": "package use\n\nimport l \"x/lib\"\n\nvar _ l.Shape\n",
		"dot import":     "package use\n\nimport . \"x/lib\"\n\nvar _ Shape\n",
	} {
		t.Run(name, func(t *testing.T) {
			e := indexed(t, map[string]string{"go.mod": mod, "lib/t.go": lib, "use/u.go": use})
			text := compactText(t, e, core.QueryRequest{Action: "callers", Query: "lib/t.go::Shape"})
			if strings.Contains(text, ", complete;") || !strings.Contains(text, "use/u.go:5") {
				t.Errorf("want use/u.go:5 possible:\n%s", text)
			}
		})
	}
	// The same package names it bare.
	e = indexed(t, map[string]string{"go.mod": mod, "lib/t.go": lib, "lib/v.go": "package lib\n\nvar _ Shape\n"})
	if text := compactText(t, e, core.QueryRequest{Action: "callers", Query: "lib/t.go::Shape"}); !strings.Contains(text, "lib/v.go:3") || strings.Contains(text, ", complete;") {
		t.Errorf("want lib/v.go:3 possible:\n%s", text)
	}
}
