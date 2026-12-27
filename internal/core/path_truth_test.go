package core_test

import (
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/core"
)

// After a depth cut a longer forward path may exist: the reverse is not the only
// one.
func TestPathDoesNotSayOnlyTheReverseAfterADepthCut(t *testing.T) {
	e := indexed(t, map[string]string{"go.mod": "module ex\n\ngo 1.24\n",
		"m/m.go": "package m\n\nfunc A()  { b() }\nfunc b()  { c() }\nfunc c()  { d() }\nfunc d()  { Z() }\nfunc Z()  { A() }\nfunc e1() {}\n"})
	text := compactText(t, e, core.QueryRequest{Action: "path", Query: "A", Args: map[string]any{"to": "Z", "depth": 2}})
	if !strings.Contains(text, "\nthe reverse exists, m/m.go::Z leads to m/m.go::A:") || strings.Contains(text, "only the reverse") {
		t.Errorf("after a depth cut:\n%s", text)
	}
}

// A hint names a declaration of the language asked for, or none.
func TestDeclaredAtKeepsToOneLanguage(t *testing.T) {
	e := indexed(t, map[string]string{"go.mod": "module ex\n\ngo 1.24\n",
		"b/b.go":   "package b\n\ntype Conf struct{}\n",
		"web/x.ts": "export interface Conf { a: number }\n"})
	if text := compactText(t, e, core.QueryRequest{Action: "callers", Query: "b.Conf.missing"}); !strings.Contains(text, "declared at b/b.go:3") || strings.Contains(text, "web/x.ts") {
		t.Errorf("a Go name:\n%s", text)
	}
	if text := compactText(t, e, core.QueryRequest{Action: "callers", Query: "Conf.missing"}); strings.Contains(text, "declared at") {
		t.Errorf("a name of no language:\n%s", text)
	}
}
