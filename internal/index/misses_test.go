package index

import (
	"slices"
	"testing"
)

// A receiver's type follows method results, fields, promoted members, make and
// conversions, also across packages and after an incremental run.
func TestReceiverTypesAcrossPackages(t *testing.T) {
	files := map[string]string{
		"go.mod":            "module ex\n",
		"types/types.go":    "package types\n\ntype Type struct{}\n\nfunc (*Type) Kind() int { return 0 }\n\ntype Header map[string]string\n\nfunc (Header) Set(k string) {}\n\ntype Other struct{}\n\nfunc (Other) Kind() int { return 1 }\n\nfunc (Other) Set(k string) {}\n",
		"ir/ir.go":          "package ir\n\nimport \"ex/types\"\n\ntype Node interface{ Type() *types.Type }\n\ntype mini struct{ typ *types.Type }\n\nfunc (m *mini) Type() *types.Type { return m.typ }\n\ntype Expr struct {\n\tmini\n\tX Node\n}\n",
		"use/use.go":        "package use\n\nimport (\n\t\"ex/ir\"\n\t\"ex/types\"\n)\n\nfunc viaIface(n ir.Node) { n.Type().Kind() }\n\nfunc viaPromoted(e *ir.Expr) {\n\tt := e.Type()\n\tt.Kind()\n}\n\nfunc viaField(e *ir.Expr) { e.X.Type().Kind() }\n\nfunc viaMake() {\n\th := make(types.Header)\n\th.Set(\"a\")\n}\n\nfunc viaConv(m map[string]string) { types.Header(m).Set(\"a\") }\n",
		"types/dot_test.go": "package types_test\n\nimport . \"ex/types\"\n\nfunc useDot() { Free() }\n",
		"types/free.go":     "package types\n\nfunc Free() {}\n",
	}
	dir := writeTree(t, files)
	st := newParityStore(t)
	index(t, st, dir)
	check := func() {
		t.Helper()
		for qn, want := range map[string][]string{
			"types/types.go::Type.Kind":  {"use/use.go::viaField", "use/use.go::viaIface", "use/use.go::viaPromoted"},
			"types/types.go::Header.Set": {"use/use.go::viaConv", "use/use.go::viaMake"},
			"types/types.go::Other.Kind": nil,
			"types/types.go::Other.Set":  nil,
			"types/free.go::Free":        {"types/dot_test.go::useDot"},
		} {
			if got := callersIn(t, st, qn); !slices.Equal(got, want) {
				t.Errorf("callers of %s = %v, want %v", qn, got, want)
			}
		}
	}
	check()
	writeInto(t, dir, "use/use.go", files["use/use.go"]+"\n// changed\n")
	index(t, st, dir)
	check()
}

// The package under test cannot name what its external test package declares.
func TestExternalTestPackageIsNotLinked(t *testing.T) {
	dir := writeTree(t, map[string]string{
		"go.mod":          "module ex\n",
		"lib/lib.go":      "package lib\n\ntype A interface{ Append() }\n",
		"lib/a_test.go":   "package lib\n\nfunc in(a A) { a.Append() }\n",
		"lib/ext_test.go": "package lib_test\n\ntype E struct{}\n\nfunc (E) Append() {}\n",
	})
	st := newParityStore(t)
	index(t, st, dir)
	if got := callersIn(t, st, "lib/ext_test.go::E.Append"); got != nil {
		t.Errorf("callers of the external test method = %v, want none", got)
	}
}

// A local's scope starts where its declaration ends: the right side of
// zero := func() { zero() } still names the package's zero.
func TestLocalScopeStartsAfterItsDeclaration(t *testing.T) {
	st := newParityStore(t)
	index(t, st, writeTree(t, map[string]string{
		"go.mod": "module ex\n",
		"p/p.go": "package p\n\nfunc zero(n int) {}\n\nfunc use() {\n\tzero := func(n int) { zero(n) }\n\tzero(1)\n}\n\nfunc before() {\n\tzero(1)\n\tzero := 2\n\t_ = zero\n}\n\nfunc cases(n int) {\n\tswitch n {\n\tcase 1:\n\t\tzero := 1\n\t\t_ = zero\n\tcase 2:\n\t\tzero := func() { zero(n) }\n\t\tzero()\n\t}\n}\n",
	}))
	want := []string{"p/p.go::before", "p/p.go::cases", "p/p.go::use"}
	if got := callersIn(t, st, "p/p.go::zero"); !slices.Equal(got, want) {
		t.Errorf("callers of zero = %v, want %v", got, want)
	}
}
