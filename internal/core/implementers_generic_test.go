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
