package core_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/core"
)

// "Who implements X" is a question of its own name, answered by the rows that
// callers lists for an interface.
func TestImplementersAction(t *testing.T) {
	e := indexed(t, map[string]string{
		"go.mod": "module ex\n\ngo 1.24\n",
		"a/a.go": "package a\n\ntype Store interface {\n\tPut()\n\tGet()\n}\n\nfunc use(s Store) { s.Put() }\n\ntype Both interface {\n\tStore\n}\n",
		"b/b.go": "package b\n\ntype Disk struct{}\n\nfunc (Disk) Put() {}\nfunc (Disk) Get() {}\n\ntype Mem struct{}\n\nfunc (Mem) Put() {}\nfunc (Mem) Get() {}\n",
		"c/c.ts": "export class Shape { area() { return 1 } }\n",
	})
	want := "b/b.go:3 Disk implements d1 | type Disk struct{}\nb/b.go:8 Mem implements d1 | type Mem struct{}\n" +
		"-- implementers of a/a.go::Store: 2, complete; index fresh; embedded method sets counted in indexed files, tests included\n"
	for _, action := range []string{"implementers", "implements"} {
		if text := compactText(t, e, core.QueryRequest{Action: action, Query: "a/a.go::Store"}); text != want {
			t.Errorf("%s:\n%s\nwant:\n%s", action, text, want)
		}
	}
	text := compactText(t, e, core.QueryRequest{Action: "implementers", Query: "a/a.go::Store.Put"})
	if !strings.Contains(text, "b/b.go:5 Disk.Put implements d1") || !strings.Contains(text, "b/b.go:10 Mem.Put implements d1") {
		t.Errorf("method implementers:\n%s", text)
	}

	// Nothing implements a function; an interface of embedded ones has their
	// methods; a TypeScript class is asked who extends it.
	for symbol, has := range map[string][]string{
		"a/a.go::use":   {"is a function, not an interface", ": 0, "},
		"a/a.go::Both":  {": 2, complete"},
		"c/c.ts::Shape": {": 0, complete"},
		"b/b.go::Disk":  {"is a type, not an interface", ": 0, "},
	} {
		text := compactText(t, e, core.QueryRequest{Action: "implementers", Query: symbol})
		for _, h := range has {
			if !strings.Contains(text, h) {
				t.Errorf("implementers %s lacks %q:\n%s", symbol, h, text)
			}
		}
	}

	// impact walks no implements edge: it says where they are listed.
	for _, symbol := range []string{"a/a.go::Store", "a/a.go::Store.Put"} {
		if text := compactText(t, e, core.QueryRequest{Action: "impact", Query: symbol}); !strings.Contains(text, "2 implementers are not listed here: action=implementers\n") {
			t.Errorf("impact %s does not point to implementers:\n%s", symbol, text)
		}
	}

	out, err := e.Query(context.Background(), core.QueryRequest{Action: "implements", Query: "a/a.go::Store"})
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(out["implementers"]); got != "[b/b.go::Disk b/b.go::Mem]" || out["action"] != "implementers" {
		t.Errorf("json %v implementers = %s", out["action"], got)
	}
}
