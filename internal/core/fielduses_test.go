package core_test

import (
	"context"
	"os/exec"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/core"
	"github.com/FreePeak/LeanKG/internal/store"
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
	e := typedFields(indexed(t, fieldProject))
	ask := func(q string) string {
		return compactText(t, e, core.QueryRequest{Action: "callers", Query: q})
	}
	for q, want := range map[string]struct{ has, lacks []string }{
		"Shape.Name": {
			has: []string{"lib/t.go:7 field Shape.Name (uses by reflection, whole-value copy or comparison are not covered) | Name string", "lib/t.go:11 Shape.Rename writes",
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
	e := typedFields(indexed(t, files))
	text := compactText(t, e, core.QueryRequest{Action: "callers", Query: "Shape.Name"})
	for _, s := range []string{"use/v.go:10 G possible", "use/w.go:5 W possible", "possible=2"} {
		if !strings.Contains(text, s) {
			t.Errorf("missing %q:\n%s", s, text)
		}
	}
	if strings.Contains(text, ", complete;") || strings.Contains(text, "v.go:12") {
		t.Errorf("want not complete and no external literal:\n%s", text)
	}
}

// A literal that gives the values without names uses the field, in whatever form
// its type is written, also in a file that never spells the field.
func TestGoFieldUsesLiteralForms(t *testing.T) {
	const imp = "package use\n\nimport \"x/lib\"\n\n"
	files := map[string]string{
		"go.mod":      "module x\n\ngo 1.24\n",
		"lib/t.go":    "package lib\n\ntype Null[T any] struct {\n\tV     T\n\tValid bool\n}\n\ntype P struct {\n\tAge int\n}\n",
		"lib/a.go":    "package lib\n\ntype (\n\tAlias = P\n\tList  []*P\n\tByKey map[P]int\n)\n",
		"use/gen.go":  imp + "var G = lib.Null[string]{\"a\", true}\n\nvar GS = []lib.Null[int]{{1, true}}\n",
		"use/al.go":   imp + "var A = lib.Alias{1}\n",
		"use/list.go": imp + "var L = lib.List{{2}}\n",
		"use/sl.go":   imp + "var S = []lib.P{{3}}\n\nvar N = new(lib.P)\n",
		"use/map.go":  imp + "var M = map[lib.P]int{{4}: 0}\n\nvar K = lib.ByKey{{5}: 0}\n",
	}
	e := typedFields(indexed(t, files))
	for q, want := range map[string][]string{
		"P.Age": {"use/al.go:5 A writes", "use/list.go:5 L writes", "use/sl.go:5 S writes", "use/map.go:5 M writes",
			"use/map.go:7 K writes", ": 5, complete;"},
		"Null.Valid": {"use/gen.go:5 G writes", "use/gen.go:7 GS writes", ": 2, complete;"},
	} {
		text := compactText(t, e, core.QueryRequest{Action: "callers", Query: q})
		for _, s := range want {
			if !strings.Contains(text, s) {
				t.Errorf("%s: missing %q:\n%s", q, s, text)
			}
		}
	}
	// A struct of the same shape converts without naming the field: not complete.
	files["use/conv.go"] = imp + "type Twin struct {\n\tAge int\n}\n\nfunc C(p lib.P) Twin { return Twin(p) }\n"
	// A file the build leaves out is not typed, so its literal is possible.
	files["use/w.go"] = "//go:build never\n\npackage use\n\nimport \"x/lib\"\n\nvar W = lib.P{6}\n"
	text := compactText(t, typedFields(indexed(t, files)), core.QueryRequest{Action: "callers", Query: "P.Age"})
	for _, s := range []string{"use/conv.go:9 C possible", "use/w.go:7 possible", "possible=2"} {
		if !strings.Contains(text, s) {
			t.Errorf("missing %q:\n%s", s, text)
		}
	}
	if strings.Contains(text, ", complete;") {
		t.Errorf("want not complete:\n%s", text)
	}
}

// Imports from outside the project are not read: a value of an unknown type is
// possible, and no answer that holds one is complete.
func TestGoFieldUsesOutsideTypes(t *testing.T) {
	t.Setenv("PATH", "")
	t.Setenv("GOROOT", "")
	e := typedFields(indexed(t, map[string]string{
		"go.mod":   "module x\n\ngo 1.24\n\nrequire example.com/ext v1.0.0\n",
		"lib/t.go": "package lib\n\nimport \"example.com/ext\"\n\ntype P struct {\n\text.Base\n\tAge int\n}\n\ntype Q struct{ P }\n",
		"use/u.go": "package use\n\nimport (\n\t\"example.com/ext\"\n\t\"x/lib\"\n)\n\nfunc F(p lib.P, q lib.Q) {\n\t_ = p.Age\n\t_ = ext.Make(p).Age\n\t_ = q.Age\n}\n",
	}))
	text := compactText(t, e, core.QueryRequest{Action: "callers", Query: "P.Age"})
	// q.Age is promoted past a type that is not read, which may hold an Age.
	for _, s := range []string{"use/u.go:9 F reads", ":10 F possible", ":11 F possible", "possible=2"} {
		if !strings.Contains(text, s) {
			t.Errorf("missing %q:\n%s", s, text)
		}
	}
	if strings.Contains(text, ", complete;") {
		t.Errorf("want not complete:\n%s", text)
	}
}

// The working folder is read: a file not committed counts, and vendored code that
// may use the field leaves the answer not verified.
func TestGoFieldUsesVendoredAndUncommitted(t *testing.T) {
	files := map[string]string{
		"go.mod":                    "module x\n\ngo 1.24\n",
		"lib/t.go":                  "package lib\n\ntype P struct {\n\tAge int\n}\n",
		"vendor/example.com/v/v.go": "package v\n\nimport \"x/lib\"\n\nvar V = []lib.P{{1}}\n",
	}
	text := compactText(t, typedFields(indexed(t, files)), core.QueryRequest{Action: "callers", Query: "P.Age"})
	if strings.Contains(text, ", complete;") || !strings.Contains(text, "vendor/example.com/v/v.go") {
		t.Errorf("vendored:\n%s", text)
	}
	dir, write, run := liveRepo(t)
	for _, name := range []string{"go.mod", "lib/t.go"} {
		write(name, files[name])
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "."}, {"-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-qm", "c"}} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
	}
	run()
	write("use/new.go", "package use\n\nimport \"x/lib\"\n\nvar N = lib.P{Age: 2}\n")
	st, err := store.OpenBackend(context.Background(), store.OpenOptions{DBPath: liveDB, Mode: store.RO})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	e := typedFields(core.New(st, core.Options{ProjectDir: dir}))
	t.Cleanup(func() { e.Close() })
	if text := compactText(t, e, core.QueryRequest{Action: "callers", Query: "P.Age"}); !strings.Contains(text, "use/new.go:5 N writes") {
		t.Errorf("uncommitted:\n%s", text)
	}
}
