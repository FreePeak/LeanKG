package core_test

import (
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/core"
)

// The impact of a type walks into functions and variables. The uses of the type
// stay checked beside them, and a variable, whose uses are not checked, keeps
// the answer from complete.
func TestGoTypeImpactState(t *testing.T) {
	const mod = "module x\n\ngo 1.22\n"
	const lib = "package lib\n\ntype Shape struct{}\n"
	const fn = "package use\n\nimport \"x/lib\"\n\nfunc F(s lib.Shape) {}\n\nfunc G() { F(lib.Shape{}) }\n"
	impact := func(files map[string]string) string {
		files["go.mod"], files["lib/t.go"] = mod, lib
		return compactText(t, indexed(t, files), core.QueryRequest{Action: "impact", Query: "lib/t.go::Shape"})
	}
	if text := impact(map[string]string{"use/u.go": fn}); !strings.Contains(text, ", complete;") {
		t.Errorf("every use is bound:\n%s", text)
	}
	text := impact(map[string]string{"use/u.go": fn, "use/v.go": "package use\n\nimport \"x/lib\"\n\nvar _ = any(1).(lib.Shape)\n"})
	if strings.Contains(text, ", complete;") || !strings.Contains(text, "use/v.go:5") {
		t.Errorf("want use/v.go:5 possible beside the functions:\n%s", text)
	}
	// A variable on the way is looked for too.
	const v = "package use\n\nimport \"x/lib\"\n\nvar V lib.Shape\n"
	if text = impact(map[string]string{"use/u.go": v}); !strings.Contains(text, ", complete;") {
		t.Errorf("an unused variable:\n%s", text)
	}
	for name, use := range map[string]string{
		"bare":      "package use\n\nvar _ = V\n",
		"map key":   "package use\n\nvar _ = map[any]int{V: 1}\n",
		"from away": "package other\n\nimport \"x/use\"\n\nvar _ = use.V\n",
	} {
		file := "use/v.go"
		if name == "from away" {
			file = "other/v.go"
		}
		text = impact(map[string]string{"use/u.go": v, file: use})
		if strings.Contains(text, ", complete;") || !strings.Contains(text, file+":") {
			t.Errorf("%s: want the use of V possible:\n%s", name, text)
		}
	}
}
