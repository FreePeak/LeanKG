package core_test

import (
	"fmt"
	"strings"
	"testing"
)

// A type is embedded or named under an alias of it, through any number of
// aliases, however they are declared.
func TestImplementersFollowChainsOfAliases(t *testing.T) {
	const iface = "type I interface{ M() }\n\n"
	const base = "type Base struct{}\n\nfunc (Base) M() {}\n\n"
	one := func(body string) map[string]string {
		return map[string]string{"i/i.go": "package i\n\n" + iface + base + body}
	}
	chain := func(n int) string {
		out := "type A1 = Base\n"
		for k := 2; k <= n; k++ {
			out += fmt.Sprintf("type A%d = A%d\n", k, k-1)
		}
		return out
	}
	tags := map[string]string{
		"i/i.go":         "package i\n\n" + iface + base + "type Other struct{}\n\ntype A2 = A\n\ntype S struct{ A2 }\n",
		"i/a_windows.go": "package i\n\ntype A = Other\n",
		"i/z_other.go":   "//go:build !windows\n\npackage i\n\ntype A = Base\n",
	}
	for name, tc := range map[string]struct {
		files        map[string]string
		names, state string
	}{
		"two links":     {one("type (\n\tA  = Base\n\tA2 = A\n)\n\ntype S struct{ A2 }\n"), "Base S", ": 2, complete;"},
		"pointer embed": {one("type (\n\tA  = Base\n\tA2 = A\n)\n\ntype S struct{ *A2 }\n"), "Base S", ": 2, complete;"},
		"one line":      {one("type ( A = Base; A2 = A )\n\ntype S struct{ A2 }\n"), "Base S", ": 2, complete;"},
		"parenthesized": {one("type A = (Base)\n\ntype S struct{ A }\n"), "Base S", ": 2, complete;"},
		"two aliases of one name": {map[string]string{
			"q/q.go": "package q\n\ntype Base struct{}\n",
			"i/i.go": "package i\n\nimport \"ex/q\"\n\n" + iface + base + "type X = q.Base\n\ntype A = Base\n\ntype S struct{ A }\n",
		}, "Base S", ": 2, complete;"},
		"files": {map[string]string{
			"i/i.go": "package i\n\n" + iface + base + "type S struct{ A2 }\n",
			"i/a.go": "package i\n\ntype A2 = A\n",
			"i/b.go": "package i\n\ntype (\n\tA = Base\n)\n",
		}, "Base S", ": 2, complete;"},
		"packages": {map[string]string{
			"p/p.go": "package p\n\n" + base,
			"q/q.go": "package q\n\nimport \"ex/p\"\n\ntype (\n\tZ = p.Base\n)\n",
			"r/r.go": "package r\n\nimport \"ex/q\"\n\ntype (\n\tY = q.Z\n)\n",
			"i/i.go": "package i\n\nimport \"ex/r\"\n\n" + iface + "type S struct{ r.Y }\n",
		}, "Base S", ": 2, complete;"},
		"generic instance": {map[string]string{"i/i.go": "package i\n\n" + iface +
			"type G[T any] struct{}\n\nfunc (G[T]) M() {}\n\ntype (\n\tA  = G[int]\n\tA2 = A\n)\n\ntype S struct{ A2 }\n"}, "G S", ": 2, complete;"},
		"generic alias": {map[string]string{"i/i.go": "package i\n\n" + iface +
			"type G[T any] struct{}\n\nfunc (G[T]) M() {}\n\ntype (\n\tA[T any] = G[T]\n\tB[T any] = A[T]\n)\n\ntype S struct{ B[int] }\n"}, "G S", ": 2, complete;"},
		"interface alias in an interface": {map[string]string{"i/i.go": "package i\n\n" + iface + base +
			"type J = I\n\ntype K interface{ J }\n\ntype S struct{ K }\n"}, "Base S", ": 2, complete;"},
		"definition from an alias": {one("type Mid struct{ Base }\n\ntype (\n\tA  = Mid\n\tA2 = A\n)\n\ntype D A2\n\ntype S struct{ D }\n"), "Base D Mid S", ": 4, complete;"},
		"builds":                   {tags, "Base S", ": 2, complete;"},
		"error": {map[string]string{"i/i.go": "package i\n\ntype I interface{ Error() string }\n\n" +
			"type (\n\tE  = error\n\tE2 = E\n)\n\ntype S struct{ E2 }\n"}, "S", ": 1, complete;"},
		"longer than is followed": {one(chain(20) + "\ntype S struct{ A20 }\n"), "Base", "not all of I is checked"},
		"outside type": {map[string]string{"i/i.go": "package i\n\nimport \"strings\"\n\ntype I interface{ String() string }\n\n" +
			"type (\n\tA  = strings.Builder\n\tA2 = A\n)\n\ntype S struct{ A2 }\n"}, "", "i::S (strings.Builder)"},
	} {
		t.Run(name, func(t *testing.T) {
			tc.files["go.mod"] = "module ex\n\ngo 1.25\n"
			wantImplementers(t, indexed(t, tc.files), "i/i.go::I", tc.names, tc.state)
		})
	}
}

// A signature that names a chain too long to follow is not compared.
func TestImplementersDoubtALongAliasChainInASignature(t *testing.T) {
	var b strings.Builder
	b.WriteString("package i\n\ntype I interface{ M(Base) }\n\ntype Base struct{}\n\ntype A1 = Base\n")
	for k := 2; k <= 20; k++ {
		fmt.Fprintf(&b, "type A%d = A%d\n", k, k-1)
	}
	b.WriteString("\ntype S struct{}\n\nfunc (S) M(A20) {}\n")
	e := indexed(t, map[string]string{"go.mod": "module ex\n\ngo 1.25\n", "i/i.go": b.String()})
	wantImplementers(t, e, "i/i.go::I", "S?", ": 1, not verified")
}

// An embedded field has a name: it hides a method of that name from deeper down,
// and two of one name at one depth give none.
func TestImplementersSelectorOfAnEmbeddedField(t *testing.T) {
	const head = "package i\n\ntype I interface{ M() }\n\ntype Base struct{}\n\nfunc (Base) M() {}\n\ntype A = Base\n\ntype B = A\n\n"
	for name, tc := range map[string]struct{ body, names, state string }{
		"alias named like the method": {"type M = A\n\ntype T struct{ M }\n", "Base", ": 1, complete;"},
		"and its embedder":            {"type M = A\n\ntype W struct{ M }\n\ntype T struct{ W }\n", "Base", ": 1, complete;"},
		"type named like the method":  {"type M struct{ Base }\n\ntype T struct{ M }\n", "Base M", ": 2, complete;"},
		"field deeper in":             {"type W struct{ B }\n\ntype X struct{ M int }\n\ntype S struct {\n\tW\n\tX\n}\n", "Base W", ": 2, complete;"},
		"one method twice":            {"type S struct {\n\tB\n\tBase\n}\n", "Base", ": 1, complete;"},
		"twice, wrapped":              {"type W struct{ B }\n\ntype X struct{ Base }\n\ntype S struct {\n\tW\n\tX\n}\n", "Base W X", ": 3, complete;"},
		"shallower wins":              {"type W struct{ B }\n\ntype S struct {\n\tW\n\tBase\n}\n", "Base S W", ": 3, complete;"},
	} {
		t.Run(name, func(t *testing.T) {
			e := indexed(t, map[string]string{"go.mod": "module ex\n\ngo 1.25\n", "i/i.go": head + tc.body})
			wantImplementers(t, e, "i/i.go::I", tc.names, tc.state)
		})
	}
}

// The test files of a package and its _test package are two packages.
func TestImplementersTellTheTestPackagesApart(t *testing.T) {
	const prod = "package i\n\ntype I interface{ M() }\n\ntype Base struct{}\n\nfunc (Base) M() {}\n\ntype Other struct{}\n"
	const other = "package i_test\n\ntype Other struct{}\n\ntype A = Other\n\n"
	for name, tc := range map[string]struct{ in, out, names string }{
		"direct": {"type A = Base\n", "type U struct{ A }\n", "Base"},
		"chain":  {"type A = Base\n", "type B = A\n\ntype U struct{ B }\n", "Base"},
		"own":    {"type A = Other\n\ntype S struct{ A }\n", "type U struct{ A }\n", "Base"},
	} {
		t.Run(name, func(t *testing.T) {
			e := indexed(t, map[string]string{"go.mod": "module ex\n\ngo 1.25\n", "i/i.go": prod,
				"i/a_test.go": "package i\n\n" + tc.in, "i/x_test.go": other + tc.out})
			wantImplementers(t, e, "i/i.go::I", tc.names, ": 1, complete;")
		})
	}
}

// A group may break its lines after a semicolon.
func TestImplementersReadAGroupBrokenAfterASemicolon(t *testing.T) {
	e := indexed(t, map[string]string{"go.mod": "module ex\n\ngo 1.25\n", "i/i.go": "package i\n\ntype I interface{ M() }\n\n" +
		"type Base struct{}\n\nfunc (Base) M() {}\n\ntype (A = Base; B = A;\n\tC = B)\n\ntype S struct{ C }\n"})
	wantImplementers(t, e, "i/i.go::I", "Base S", ": 2, complete;")
}

// The _test package of a directory shares no name with the package or with its
// in-package tests; it imports them.
func TestImplementersKeepTheExternalTestPackageToItself(t *testing.T) {
	const prod = "package i\n\ntype I interface{ M() }\n\ntype Base struct{}\n\nfunc (Base) M() {}\n"
	const own = "type Base struct{}\n\nfunc (Base) M() {}\n\ntype W struct{ Base }\n\ntype U struct{ W }\n"
	const exports = "package i\n\ntype Exported = Base\n\ntype W struct{ M int }\n"
	for name, tc := range map[string]struct{ x, names, state string }{
		"one name, two types": {"package i_test\n\n" + own, "Base Base U W", ": 4 (3 in tests), complete;"},
		"dot import":          {"package i_test\n\nimport . \"ex/i\"\n\ntype U struct{ Exported }\n", "Base U", ": 2 (1 in tests), complete;"},
		"qualified":           {"package i_test\n\nimport \"ex/i\"\n\ntype U struct{ i.Exported }\n", "Base U", ": 2 (1 in tests), complete;"},
	} {
		t.Run(name, func(t *testing.T) {
			e := indexed(t, map[string]string{"go.mod": "module ex\n\ngo 1.25\n", "i/i.go": prod, "i/a_test.go": exports, "i/x_test.go": tc.x})
			wantImplementers(t, e, "i/i.go::I", tc.names, tc.state)
		})
	}
}

// A type defined from a struct has what the struct embeds and not what it
// declares.
func TestImplementersOfADefinitionFromATypeWithItsOwnMethod(t *testing.T) {
	e := indexed(t, map[string]string{"go.mod": "module ex\n\ngo 1.25\n", "i/i.go": "package i\n\ntype I interface{ M() }\n\n" +
		"type Base struct{}\n\nfunc (Base) M() {}\n\ntype W struct{ Base }\n\nfunc (W) M() {}\n\n" +
		"type D W\n\ntype E D\n\ntype S struct{ D }\n"})
	wantImplementers(t, e, "i/i.go::I", "Base D E S W", ": 5, complete;")
}
