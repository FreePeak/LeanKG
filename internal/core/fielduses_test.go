package core_test

import (
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/core"
)

var fieldProject = map[string]string{
	"go.mod": "module x\n\ngo 1.22\n",
	"lib/t.go": `package lib

type Base struct{ ID int }

type Shape struct {
	Base
	Name string
	size int
}

func (s *Shape) Rename(n string) { s.Name = n }

func (s Shape) Size() int { return s.size }
`,
	"use/u.go": `package use

import "x/lib"

type Other struct{ Name string }

func Read(s lib.Shape, o Other) {
	_ = s.Name
	_ = o.Name
	_ = s.ID
}

func New() *lib.Shape {
	return &lib.Shape{
		Name: "a",
		Base: lib.Base{1},
	}
}
`,
	"mid/m.go": "package mid\n\nimport \"x/lib\"\n\nfunc Get() *lib.Shape { return nil }\n",
	"far/f.go": "package far\n\nimport \"x/mid\"\n\nfunc Set() { mid.Get().Name = \"b\" }\n",
}

// The declaration leads, and every line that may use the field is possible.
func TestGoFieldUses(t *testing.T) {
	e := indexed(t, fieldProject)
	for q, want := range map[string]struct{ has, lacks []string }{
		"Shape.Name": {
			has: []string{"lib/t.go:7 field Shape.Name | Name string", "lib/t.go:11 possible", "use/u.go:8 possible",
				":9 possible", ":15 possible", "far/f.go:5 possible", "possible=5, not verified"},
			lacks: []string{", complete"},
		},
		"lib.Shape.size":       {has: []string{"lib/t.go:13 possible", "possible=1, not verified"}},
		"lib/t.go::Shape.size": {has: []string{"lib/t.go:8 field Shape.size", "lib/t.go:13 possible"}},
		"Shape.Nam":            {lacks: []string{"field Shape"}},
		"Other.Nam":            {has: []string{"not found: Other.Nam", "no field or method Nam", "Name"}},
		"Shape.Size":           {lacks: []string{"field Shape"}},
	} {
		text := compactText(t, e, core.QueryRequest{Action: "callers", Query: q})
		for _, s := range want.has {
			if !strings.Contains(text, s) {
				t.Errorf("%s: missing %q:\n%s", q, s, text)
			}
		}
		for _, s := range want.lacks {
			if strings.Contains(text, s) {
				t.Errorf("%s: unwanted %q:\n%s", q, s, text)
			}
		}
	}
}
