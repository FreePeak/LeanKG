package core_test

import "testing"

// genericCases checks the implementers of I, written in i/i.go.
func genericCases(t *testing.T, cases map[string]genericCase) {
	t.Helper()
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			tc.files["go.mod"] = "module ex\n\ngo 1.25\n"
			wantImplementers(t, indexed(t, tc.files), "i/i.go::I", tc.names, tc.state)
		})
	}
}

type genericCase struct {
	files        map[string]string
	names, state string
}

// A type defined from an instance of a generic type, or from a type in
// parentheses, has what that type embeds and none of its declared methods.
func TestImplementersFollowDefinitionsFromGenericInstances(t *testing.T) {
	const iface = "type I interface{ M() }\n\n"
	const base = "type Base struct{}\n\nfunc (Base) M() {}\n\n"
	const g = "type G[T any] struct{ Base }\n\n"
	one := func(body string) map[string]string {
		return map[string]string{"i/i.go": "package i\n\n" + iface + body}
	}
	genericCases(t, map[string]genericCase{
		"instance": {one(base + g + "type D G[int]\n\ntype S struct{ D }\n"), "Base D G S", ": 4, complete;"},
		"two arguments": {one(base + "type G[K comparable, V any] struct{ Base }\n\ntype D G[string, int]\n\ntype S struct{ D }\n"),
			"Base D G S", ": 4, complete;"},
		"of a definition": {one(base + g + "type D G[int]\n\ntype E D\n\ntype S struct{ E }\n"), "Base D E G S", ": 5, complete;"},
		"pointer and embedded": {one(base + g + "type D G[int]\n\ntype S struct{ *D }\n\ntype W struct{ *G[int] }\n\ntype D2 W\n"),
			"Base D D2 G S W", ": 6, complete;"},
		"parentheses": {one(base + g + "type D (G[int])\n\ntype Mid struct{ Base }\n\ntype E (Mid)\n\ntype S struct{ E }\n"),
			"Base D E G Mid S", ": 6, complete;"},
		"over packages": {map[string]string{
			"p/p.go": "package p\n\n" + base + g,
			"q/q.go": "package q\n\nimport \"ex/p\"\n\ntype D p.G[int]\n",
			"i/i.go": "package i\n\nimport \"ex/q\"\n\n" + iface + "type S struct{ q.D }\n",
		}, "Base D G S", ": 4, complete;"},
		"generic of generic": {one(base + g + "type H[T any] G[T]\n\ntype D H[int]\n"), "Base D G H", ": 4, complete;"},
		"a field hides": {one(base + g + "type K struct {\n\tG[int]\n\tM int\n}\n\ntype D (K)\n\ntype S struct{ D }\n"),
			"Base G", ": 2, complete;"},
		"own methods are not inherited": {one("type G[T any] struct{}\n\nfunc (G[T]) M() {}\n\ntype D G[int]\n\ntype S struct{ D }\n"),
			"G", ": 1, complete;"},
		"two definitions of one": {one(base + g + "type D G[int]\n\ntype E G[string]\n\ntype S struct {\n\tD\n\tE\n}\n"),
			"Base D E G", ": 4, complete;"},
		"a pointer type has no method": {one(base + g + "type D *G[int]\n\ntype E (*Base)\n"), "Base G", ": 2, complete;"},
		"generic interface": {one("type R[T any] interface{ M() }\n\ntype D R[int]\n\ntype S struct{ D }\n\ntype J (R[int])\n\ntype V struct{ J }\n"),
			"S V", ": 2, complete;"},
	})
}

// A generic alias stands for what it writes, whatever its arguments.
func TestImplementersApplyGenericAliasesInSignatures(t *testing.T) {
	one := func(iface, body string) map[string]string {
		return map[string]string{"i/i.go": "package i\n\n" + iface + "\n\n" + body}
	}
	const ints = "type I interface{ M(int) }"
	genericCases(t, map[string]genericCase{
		"arguments not used": {one(ints, "type X[T any] = int\n\ntype Y[K, V any] = int\n\ntype S struct{}\n\nfunc (S) M(X[string]) {}\n\n"+
			"type T struct{}\n\nfunc (T) M(Y[int, string]) {}\n\ntype H[P any] struct{}\n\nfunc (H[P]) M(X[P]) {}\n"), "H S T", ": 3, complete;"},
		"a chain": {one(ints, "type X[T any] = int\n\ntype Y = X[string]\n\ntype Z = Y\n\ntype W[T any] = X[T]\n\ntype S struct{}\n\n"+
			"func (S) M(Z) {}\n\ntype T struct{}\n\nfunc (T) M(W[bool]) {}\n\ntype U struct{}\n\nfunc (U) M([]Z) {}\n"), "S T", ": 2, complete;"},
		"of a generic type": {one("type H[T any] struct{}\n\ntype I interface{ M(H[string]) }", "type X[T any] = H[string]\n\ntype S struct{}\n\n"+
			"func (S) M(X[int]) {}\n\ntype U struct{}\n\nfunc (U) M(H[int]) {}\n"), "S", ": 1, complete;"},
		"another package": {map[string]string{
			"p/p.go": "package p\n\ntype X[T any] = int\n",
			"i/i.go": "package i\n\nimport \"ex/p\"\n\n" + ints + "\n\ntype S struct{}\n\nfunc (S) M(p.X[bool]) {}\n",
		}, "S", ": 1, complete;"},
		"arguments used": {one("type I interface{ M([]int) }", "type X[T any] = []T\n\ntype S struct{}\n\nfunc (S) M(X[int]) {}\n"),
			"S?", ": 1, not verified"},
	})
}

// An interface that embeds the predeclared error, or is defined from it, gives
// Error to the structs that embed it.
func TestImplementersFollowInterfacesThatEmbedError(t *testing.T) {
	one := func(body string) map[string]string {
		return map[string]string{"i/i.go": "package i\n\ntype I interface{ Error() string }\n\n" + body}
	}
	genericCases(t, map[string]genericCase{
		"embedded":                  {one("type E interface{ error }\n\ntype S struct{ E }\n"), "S", ": 1, complete;"},
		"with a method, in a group": {one("type (\n\tE interface {\n\t\terror\n\t\tX()\n\t}\n)\n\ntype S struct{ E }\n"), "S", ": 1, complete;"},
		"two deep":                  {one("type E interface{ error }\n\ntype F interface{ E }\n\ntype S struct{ F }\n\ntype T struct{ *S }\n"), "S T", ": 2, complete;"},
		"definitions": {one("type E error\n\ntype F (E)\n\ntype G interface{ error }\n\ntype H G\n\ntype S struct{ F }\n\ntype T struct{ H }\n"),
			"S T", ": 2, complete;"},
		"under an alias": {one("type E = error\n\ntype F interface{ E }\n\ntype A = F\n\ntype S struct{ A }\n\ntype D E\n\ntype T struct{ D }\n"),
			"S T", ": 2, complete;"},
		"over packages": {map[string]string{
			"p/p.go": "package p\n\ntype A = error\n\ntype E interface{ error }\n",
			"i/i.go": "package i\n\nimport \"ex/p\"\n\ntype I interface{ Error() string }\n\ntype F interface{ p.A }\n\n" +
				"type S struct{ F }\n\ntype T struct{ p.E }\n",
		}, "S T", ": 2, complete;"},
		"two of them hide each other": {one("type E interface{ error }\n\ntype F interface{ error }\n\ntype S struct {\n\tE\n\tF\n}\n\n" +
			"type T struct {\n\tE\n\terror\n}\n\ntype U struct {\n\tE\n\tError string\n}\n\ntype V struct{ E }\n"), "V", ": 1, complete;"},
		"a package's own error": {map[string]string{
			"p/p.go": "package p\n\ntype error interface{ Other() }\n\ntype E interface{ error }\n\ntype S struct{ E }\n",
			"i/i.go": "package i\n\ntype I interface{ Error() string }\n",
		}, "", "complete;"},
	})
}

// An alias of an unnamed struct is no type of its own, and what embeds it or is
// defined from it still has the methods.
func TestImplementersDoNotListAnAliasOfAnUnnamedStruct(t *testing.T) {
	const head = "package i\n\ntype I interface{ M() }\n\ntype Base struct{}\n\nfunc (Base) M() {}\n\n"
	genericCases(t, map[string]genericCase{
		"alias": {map[string]string{"i/i.go": head + "type A = struct{ Base }\n\ntype B = A\n\ntype S struct{ B }\n\ntype D A\n\n" +
			"type T struct{ D }\n\ntype P = (struct{ *Base })\n"}, "Base D S T", ": 4, complete;"},
	})
}

// Of two declarations of a type by build, the one of this build says what the
// type embeds and is defined from.
func TestImplementersReadTheDeclarationOfThisBuild(t *testing.T) {
	const base = "type Base struct{}\n\nfunc (Base) M() {}\n\ntype G[T any] struct{ Base }\n\n"
	pair := func(iface, rest, on, off string) map[string]string {
		return map[string]string{
			"i/i.go":     "package i\n\ntype I " + iface + "\n\n" + rest + "type S struct{ D }\n",
			"i/a_off.go": "//go:build otherbuild\n\npackage i\n\ntype D " + off + "\n",
			"i/b_on.go":  "//go:build !otherbuild\n\npackage i\n\ntype D " + on + "\n",
		}
	}
	const m, e = "interface{ M() }", "interface{ Error() string }"
	genericCases(t, map[string]genericCase{
		"instance elsewhere":  {pair(m, base, "struct{}", "G[int]"), "Base G", ": 2, complete;"},
		"embeds elsewhere":    {pair(m, base, "int", "struct{ Base }"), "Base G", ": 2, complete;"},
		"error elsewhere":     {pair(e, "", "int", "error"), "", "complete;"},
		"interface elsewhere": {pair(e, "", "interface{ Q() }", "interface{ error }"), "", "complete;"},
		"struct elsewhere":    {pair(e, "", "int", "struct{ error }"), "", "complete;"},
		"instance here":       {pair(m, base, "G[int]", "struct{}"), "Base D G S", ": 4, complete;"},
		"error here":          {pair(e, "", "error", "int"), "S", ": 1, complete;"},
	})
}
