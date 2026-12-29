package core_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/FreePeak/LeanKG/internal/core"
)

// twoModules is one repository with two modules of one path, each with its own
// lib.K and its own user of it.
func twoModules() map[string]string {
	files := map[string]string{}
	for _, m := range []string{"m1", "m2"} {
		files[m+"/go.mod"] = "module ex.com/m\n\ngo 1.24\n"
		files[m+"/lib/k.go"] = "package lib\n\ntype K struct{ Field int }\n\nfunc Get() K { return K{} }\n"
		files[m+"/use/u.go"] = "package use\n\nimport \"ex.com/m/lib\"\n\nfunc F(k lib.K) int { return k.Field + lib.Get().Field }\n"
	}
	return files
}

// An import is the package of the module that writes it.
func TestGoFieldTwoModulesOfOnePath(t *testing.T) {
	e := typedFields(indexed(t, twoModules()))
	for m, other := range map[string]string{"m1": "m2/", "m2": "m1/"} {
		fieldAsk(t, e, m+"/lib/k.go::K.Field", []string{m + "/use/u.go:5 F reads", "complete;"}, []string{other})
	}
	// From outside both, the path names either: nothing is certain there.
	files := twoModules()
	files["go.mod"] = "module ex.com/root\n\ngo 1.24\n"
	files["out/o.go"] = "package out\n\nimport \"ex.com/m/lib\"\n\nfunc F(k lib.K) int { return k.Field }\n"
	e = typedFields(indexed(t, files))
	for _, m := range []string{"m1", "m2"} {
		fieldAsk(t, e, m+"/lib/k.go::K.Field", []string{m + "/use/u.go:5 F reads", "out/o.go:5 possible", "not verified", "two modules declare ex.com/m/lib"},
			[]string{"out/o.go:5 F", ", complete;"})
	}
}

// The same fault in the indexed links, which the field code does not use: m2's
// calls are bound to m1.
func TestGoCallersTwoModulesOfOnePath(t *testing.T) {
	t.Skip("known fault of the index: an import is resolved to the first module of its path (internal/index/gomod.go, resolve)")
	e := indexed(t, twoModules())
	fieldAsk(t, e, "m1/lib/k.go::Get", []string{"m1/use/u.go"}, []string{"m2/"})
	fieldAsk(t, e, "m2/lib/k.go::Get", []string{"m2/use/u.go"}, []string{"m1/"})
	fieldAsk(t, e, "m1/lib/k.go::K", []string{"m1/use/u.go"}, []string{"m2/"})
	fieldAsk(t, e, "m2/lib/k.go::K", []string{"m2/use/u.go"}, []string{"m1/"})
}

// A generic struct of the same fields is converted to as name[...].
func TestGoFieldGenericLookAlike(t *testing.T) {
	fieldAsk(t, typedFields(indexed(t, map[string]string{
		"go.mod":    "module x\n\ngo 1.24\n",
		"lib/k.go":  "package lib\n\ntype K struct{ Field int }\n\nfunc Get() K { return K{} }\n",
		"wire/w.go": "package wire\n\ntype D[T any] struct{ Field int }\n",
		"conv/c.go": "package conv\n\nimport (\n\t\"x/lib\"\n\t\"x/wire\"\n)\n\nvar V = wire.D[int](lib.Get())\n",
	})), "K.Field", []string{"conv/c.go:8 possible"}, []string{", complete;"})
}

// A value moves between the type and a struct with no name without a
// conversion, also where neither is spelled.
func TestGoFieldUnnamedStructAssigned(t *testing.T) {
	fieldAsk(t, typedFields(indexed(t, map[string]string{
		"go.mod":   "module x\n\ngo 1.24\n",
		"lib/k.go": "package lib\n\ntype K struct{ Field int }\n\nfunc Get() K { return K{} }\n",
		"use/u.go": "package use\n\nfunc Take(v struct{ Field int }) {}\n\nvar Inner struct{ Field int }\n\nfunc Give() (v struct{ Field int }) { return }\n",
		"far/a.go": "package far\n\nimport (\n\t\"x/lib\"\n\t\"x/use\"\n)\n\nfunc A() {\n\tuse.Take(lib.Get())\n\tuse.Inner = lib.Get()\n\tk := lib.Get()\n\tk = use.Give()\n\t_ = k\n}\n",
		"use/v.go": "package use\n\nimport \"x/lib\"\n\nfunc B(k lib.K) struct{ Field int } {\n\tvar x struct{ Field int } = k\n\t_ = x\n\treturn k\n}\n",
		"use/w.go": "package use\n\nimport \"x/lib\"\n\nfunc C(x struct{ Field int }, c chan lib.K) (k lib.K) {\n\tc <- x\n\tk = x\n\treturn x\n}\n",
	})), "K.Field", []string{"far/a.go:9 possible", "\n:10 possible", "\n:12 possible", "use/v.go:6 possible", "\n:8 possible |",
		"use/w.go:6 possible", "\n:7 possible", "possible=8"}, []string{", complete;"})
}

// A Go file that is a link is left out of the index and is not read: named.
func TestGoFieldLinkLeftOut(t *testing.T) {
	e := typedFields(indexed(t, map[string]string{
		"go.mod":   "module x\n\ngo 1.24\n",
		"lib/k.go": "package lib\n\ntype K struct{ Field int }\n",
		"use/u.go": "package use\n\nimport \"x/lib\"\n\nfunc F(k lib.K) int { return k.Field }\n",
	}))
	out := filepath.Join(t.TempDir(), "o.go")
	if err := os.WriteFile(out, []byte("package use\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(out, filepath.Join(core.ProjectDirOf(e), "use", "linked.go")); err != nil {
		t.Fatal(err)
	}
	fieldAsk(t, e, "K.Field", []string{"use/u.go:5 F reads", "use/linked.go", "not verified", "uses by reflection, whole-value copy or comparison are not covered"},
		[]string{", complete;"})
}
