package index

import (
	"context"
	"reflect"
	"testing"
)

// The pre-pass must see what the full extraction sees: the same names, package,
// build line and declarations, inline interfaces included.
func TestGoNamesMatchesExtraction(t *testing.T) {
	sources := map[string]string{
		"a.go":   "//go:build linux\n\npackage a\n\ntype T struct{ f interface{ Close() error } }\n\nfunc (t T) M(w interface{ Write([]byte) }) {\n\tvar r interface{ Read() }\n\tr.Read()\n\tw.Write(nil)\n}\n\nvar V, U = 1, 2\n",
		"bad.go": "package a\n\nfunc F() {\n\nfunc G() {}\n",
	}
	for rel, src := range sources {
		full, err := extractFileAs(context.Background(), rel, []byte(src), "go")
		if err != nil {
			t.Fatal(err)
		}
		names, err := goNames(context.Background(), rel, []byte(src))
		if err != nil {
			t.Fatal(err)
		}
		if names.pkg != full.pkg || names.build != full.build || !reflect.DeepEqual(names.decls, full.decls) {
			t.Errorf("%s: pkg/build/decls differ: %+v / %+v", rel, names.decls, full.decls)
		}
		key := func(fe fileElements) (out [][3]string) {
			for _, e := range fe.elements {
				out = append(out, [3]string{e.qn, e.name, e.etype})
			}
			return out
		}
		if got, want := key(names), key(full); len(want) == 0 || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: elements %v, want %v", rel, got, want)
		}
	}
}
