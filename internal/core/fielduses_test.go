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

func TestGoFieldUses(t *testing.T) {
	e := indexed(t, fieldProject)
	ask := func(q string) string {
		return compactText(t, e, core.QueryRequest{Action: "callers", Query: q})
	}
	for q, want := range map[string]struct{ has, lacks []string }{
		"Shape.Name": {
			has: []string{"lib/t.go:7 field Shape.Name | Name string", "lib/t.go:11 Shape.Rename writes",
				"use/u.go:8 Read reads", "use/u.go:15 New writes", "far/f.go:5 Set writes", ": 4, complete;"},
			lacks: []string{"use/u.go:9", "possible"},
		},
		"lib.Shape.size":     {has: []string{"lib/t.go:13 Shape.Size reads", ": 1, complete;"}},
		"lib/t.go::Shape.ID": {has: []string{"lib/t.go:3 field Base.ID", "use/u.go:10 Read reads", "use/u.go:16 New writes", ": 2, complete;"}},
		"Shape.Nam":          {has: []string{"not found: Shape.Nam", "no field or method Nam", "Name"}},
		"Shape.Size":         {lacks: []string{"field Shape"}},
		"Other.Name":         {has: []string{"use/u.go:9 Read reads", ": 1, complete;"}, lacks: []string{"use/u.go:8"}},
	} {
		text := ask(q)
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

// A place the types do not say is possible, never dropped and never certain.
func TestGoFieldUsesPossible(t *testing.T) {
	files := map[string]string{"use/v.go": `package use

import (
	"example.com/ext"
	"x/lib"
)

var _ lib.Shape

func G(v ext.T) { _ = v.Name }

func H() { _ = ext.Cookie{Name: "external, no field of ours"} }
`, "use/w.go": "//go:build never\n\npackage use\n\nfunc W(s shape) { _ = s.Name }\n"}
	for name, src := range fieldProject {
		files[name] = src
	}
	e := indexed(t, files)
	text := compactText(t, e, core.QueryRequest{Action: "callers", Query: "Shape.Name"})
	for _, s := range []string{"use/v.go:10 possible", "use/w.go:5 possible", "possible=2"} {
		if !strings.Contains(text, s) {
			t.Errorf("missing %q:\n%s", s, text)
		}
	}
	if strings.Contains(text, ", complete;") || strings.Contains(text, "v.go:12") {
		t.Errorf("want not complete and no external literal:\n%s", text)
	}
}
