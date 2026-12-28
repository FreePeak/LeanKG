package core_test

import (
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/core"
)

// Vendored code is not indexed: where it can use the target, the answer names it
// and is not complete.
func TestGoVendoredUsers(t *testing.T) {
	lib := "package lib\n\ntype Mode int\n\ntype Shape struct{}\n\nfunc (s Shape) Area() {}\n\n" +
		"type Printer interface{ Print() }\n\nconst Raw = 1\n\nfunc Fprint() {}\n\nfunc Unused() {}\n"
	std := map[string]string{
		"src/go.mod":                            "module std\n",
		"src/cmd/main.go":                       "package main\n",
		"src/cmd/go.mod":                        "module cmd\n",
		"src/go/lib/t.go":                       lib,
		"src/cmd/vendor/example.com/v/use.go":   "package v\n\nimport l \"go/lib\"\n\nvar _ l.Mode\n\nfunc F(s l.Shape) { s.Area(); l.Fprint() }\n",
		"src/cmd/vendor/example.com/w/print.go": "package w\n\ntype T struct{}\n\nfunc (T) Print() {}\n",
	}
	e := indexed(t, std)
	for _, c := range []struct{ action, target, file string }{
		{"callers", "Mode", "v/use.go"},
		{"callers", "Fprint", "v/use.go"},
		{"impact", "Fprint", "v/use.go"},
		{"impact", "Mode", "v/use.go"},
		{"callers", "Shape.Area", "v/use.go"},
		{"implementers", "Printer", "w/print.go"},
	} {
		text := compactText(t, e, core.QueryRequest{Action: c.action, Query: "src/go/lib/t.go::" + c.target})
		if strings.Contains(text, ", complete;") || !strings.Contains(text, "src/cmd/vendor/example.com/"+c.file) {
			t.Errorf("%s %s: want the vendored file named: %q", c.action, c.target, text)
		}
	}
	if text := compactText(t, e, core.QueryRequest{Action: "callers", Query: "src/go/lib/t.go::Unused"}); !strings.Contains(text, ", complete;") {
		t.Errorf("no vendored file spells it:\n%s", text)
	}
	// A dependency cannot import the project that vendors it.
	e = indexed(t, map[string]string{
		"go.mod":                      "module example.com/m\n",
		"lib/t.go":                    lib,
		"vendor/example.com/dep/d.go": "package dep\n\nimport \"example.com/other/lib\"\n\nvar _ lib.Mode\n\nfunc F() { lib.Fprint() }\n",
	})
	for _, target := range []string{"Mode", "Fprint"} {
		if text := compactText(t, e, core.QueryRequest{Action: "callers", Query: "lib/t.go::" + target}); !strings.Contains(text, ", complete;") {
			t.Errorf("%s: vendor imports nothing of the project:\n%s", target, text)
		}
	}
}
