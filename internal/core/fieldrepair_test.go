package core_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/core"
)

func fieldAsk(t *testing.T, e *core.Engine, q string, has, lacks []string) {
	t.Helper()
	text := compactText(t, e, core.QueryRequest{Action: "callers", Query: q})
	for _, s := range has {
		if !strings.Contains(text, s) {
			t.Errorf("%s: missing %q:\n%s", q, s, text)
		}
	}
	for _, s := range lacks {
		if strings.Contains(text, s) {
			t.Errorf("%s: unwanted %q:\n%s", q, s, text)
		}
	}
}

// A field promoted from a struct of another package.
func TestGoFieldPromotedFromAnotherPackage(t *testing.T) {
	e := typedFields(indexed(t, map[string]string{
		"go.mod":    "module x\n\ngo 1.24\n",
		"base/b.go": "package base\n\ntype B struct {\n\tField int\n}\n",
		"lib/t.go":  "package lib\n\nimport \"x/base\"\n\ntype T struct{ base.B }\n",
		"use/u.go":  "package use\n\nimport \"x/lib\"\n\nfunc F(t lib.T) int { return t.Field }\n",
	}))
	fieldAsk(t, e, "T.Field", []string{"base/b.go:4 field B.Field", "use/u.go:5 F reads", "complete;"}, nil)
}

// A conversion copies the field: in a file that never spells it, and between
// types written differently.
func TestGoFieldConversions(t *testing.T) {
	files := map[string]string{
		"go.mod":    "module x\n\ngo 1.24\n",
		"lib/k.go":  "package lib\n\ntype K struct {\n\tField []uint8\n}\n",
		"wire/w.go": "package wire\n\ntype W struct {\n\tField []byte\n}\n\nfunc Get() W { return W{} }\n",
		"use/u.go":  "package use\n\nimport (\n\t\"x/lib\"\n\t\"x/wire\"\n)\n\nvar V = lib.K(wire.Get())\n",
		"rev/r.go":  "package rev\n\nimport (\n\t\"x/lib\"\n\t\"x/wire\"\n)\n\nfunc R(k lib.K) { _ = wire.W(k) }\n",
	}
	fieldAsk(t, typedFields(indexed(t, files)), "K.Field", []string{"use/u.go:8 possible", "rev/r.go:8 R possible", "possible=2"}, []string{", complete;"})
}

// A literal of a struct with no name, given where the type is wanted.
func TestGoFieldUnnamedStructLiterals(t *testing.T) {
	e := typedFields(indexed(t, map[string]string{
		"go.mod":   "module x\n\ngo 1.24\n",
		"lib/k.go": "package lib\n\ntype K struct{ Field int }\n\nfunc Take(K) {}\n",
		"use/u.go": "package use\n\nimport \"x/lib\"\n\nvar V lib.K = struct{ Field int }{Field: 1}\n\nfunc F() {\n\tlib.Take(struct{ Field int }{2})\n}\n\nfunc G() lib.K {\n\treturn struct{ Field int }{Field: 3}\n}\n",
	}))
	fieldAsk(t, e, "K.Field", []string{"use/u.go:5 possible", ":8 F possible", ":12 G possible", "possible=3"}, []string{", complete;"})
}

// A link out of the project is not read, and a file that cannot be read leaves
// the answer open.
func TestGoFieldUnreadableAndLinked(t *testing.T) {
	files := map[string]string{
		"go.mod":   "module x\n\ngo 1.24\n",
		"lib/k.go": "package lib\n\ntype K struct{ Field int }\n",
		"use/u.go": "package use\n\nimport \"x/lib\"\n\nfunc F(k lib.K) int { return k.Field }\n",
	}
	for name, spoil := range map[string]func(path string) error{
		"link": func(path string) error {
			out := filepath.Join(t.TempDir(), "secret.go")
			if err := os.WriteFile(out, []byte("package use\n\nvar secret = struct{ Field int }{Field: 4711}\n"), 0o600); err != nil {
				return err
			}
			if err := os.Remove(path); err != nil {
				return err
			}
			return os.Symlink(out, path)
		},
		"mode": func(path string) error { return os.Chmod(path, 0) },
	} {
		t.Run(name, func(t *testing.T) {
			e := typedFields(indexed(t, files))
			if err := spoil(filepath.Join(core.ProjectDirOf(e), "use", "u.go")); err != nil {
				t.Fatal(err)
			}
			fieldAsk(t, e, "K.Field", []string{"not verified"}, []string{"4711", ", complete;"})
		})
	}
}

// A type declared once a build answers for each declaration.
func TestGoFieldBuildVariants(t *testing.T) {
	e := typedFields(indexed(t, map[string]string{
		"go.mod":     "module x\n\ngo 1.24\n",
		"lib/a.go":   "//go:build fancy\n\npackage lib\n\ntype D struct{ Field int }\n\nfunc a(d D) int { return d.Field }\n",
		"lib/b.go":   "//go:build !fancy\n\npackage lib\n\ntype D struct{ Field string }\n\nfunc b(d D) string { return d.Field }\n",
		"lib/use.go": "package lib\n\nfunc Use(d D) { _ = d.Field }\n",
	}))
	fieldAsk(t, e, "D.Field", []string{"lib/a.go:5 field D.Field", "lib/b.go:5 field D.Field", "lib/a.go:7 a reads", "lib/b.go:7 b reads"}, nil)
	fieldAsk(t, e, "lib/a.go::D.Field", []string{"lib/a.go:7 a reads", "lib/use.go:3 Use reads"}, []string{"lib/b.go"})
	fieldAsk(t, e, "lib/b.go::D.Field", []string{"lib/b.go:7 b reads", "lib/use.go:3 Use reads"}, []string{"lib/a.go"})
}

// Without a type checker, or when it fails, the declaration is what is known.
func TestGoFieldUntyped(t *testing.T) {
	files := map[string]string{
		"go.mod":   "module x\n\ngo 1.24\n",
		"lib/k.go": "package lib\n\ntype K struct{ Field int }\n\nfunc (K) Method() {}\n",
		"use/u.go": "package use\n\nimport \"x/lib\"\n\ntype W struct{ lib.K }\n\nfunc F(w W) int { return w.Field }\n",
	}
	fieldAsk(t, indexed(t, files), "K.Field", []string{"lib/k.go:3 field K.Field", "not verified", "no type checker"}, []string{"u.go:7"})
	asked := 0
	e := core.WithFields(indexed(t, files), func(context.Context, core.FieldRequest) (core.FieldReply, error) {
		asked++
		return core.FieldReply{}, errors.New("type checking passed 10s")
	})
	fieldAsk(t, e, "W.Field", []string{"lib/k.go:3 field K.Field", "not verified", "type checking passed 10s"}, nil)
	// No type is checked for a name that no declaration has as a field.
	asked = 0
	for _, q := range []string{"K.Method", "W.Method", "K.Nothing", "W.Nothing"} {
		compactText(t, e, core.QueryRequest{Action: "callers", Query: q})
	}
	if asked != 0 {
		t.Errorf("type checks for names that are no field: %d", asked)
	}
}
