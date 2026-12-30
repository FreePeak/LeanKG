package core_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/core"
)

// nested is a target called from functions declared inside other functions.
var nested = map[string]string{
	"src/a.ts": `export function target() {}
export function make() {
  const save = () => { target(); };
  function load() { target(); }
  return { save, load };
}
export class Box {
  run() {
    const go = () => target();
    go();
  }
}
export function top() { target(); }
`,
}

// A caller declared inside a function is named after the outermost one too.
func TestNestedCallerNamesTheOuterDeclaration(t *testing.T) {
	e := indexed(t, nested)
	for _, action := range []string{"callers", "impact"} {
		text := compactText(t, e, core.QueryRequest{Action: action, Query: "target"})
		for _, want := range []string{" make > save", " make > load", " Box.run > go", ":13 top"} {
			if strings.Count(text, want) != 1 {
				t.Errorf("%s: want one row with %q:\n%s", action, want, text)
			}
		}
		if strings.Contains(text, "> top") || strings.Contains(text, "> Box.run >") {
			t.Errorf("%s: a top level caller or a method is wrapped:\n%s", action, text)
		}
		ans, err := e.QueryAnswer(t.Context(), core.QueryRequest{Action: action, Query: "target"})
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(ans.Body)
		for _, want := range []string{`"enclosing":{`, `"src/a.ts::save":"make"`, `"src/a.ts::go":"Box.run"`} {
			if !strings.Contains(string(raw), want) {
				t.Errorf("%s json: no %s:\n%s", action, want, raw)
			}
		}
	}
}

// A depth 2 answer says which level one function each row calls, and whether
// both levels are whole.
func TestDepthTwoNamesWhatEachRowCalls(t *testing.T) {
	e := indexed(t, map[string]string{
		"src/a.ts": `export function target() {}
export function one() { target(); }
export function two() {
  one();
  target();
}
export function three() {
  one();
  two();
}
export function four() {
  two();
}
`,
		// one is called back by the function it calls.
		"src/b.ts": `export function seed() { ping(); }
export function ping() { seed(); }
`,
	})
	deep := core.QueryRequest{Action: "callers", Query: "target", Args: map[string]any{"depth": 2}}
	text := compactText(t, e, deep)
	for _, want := range []string{
		"one calls d1 |", "two calls d1 via one |", "three calls d2 via one,two |", "four calls d2 via two |",
		"(depth 2): 4, complete; index fresh; both levels",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q:\n%s", want, text)
		}
	}
	ans, err := e.QueryAnswer(t.Context(), deep)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(ans.Body)
	if want := `"src/a.ts::three":["src/a.ts::one","src/a.ts::two"]`; !strings.Contains(string(raw), want) {
		t.Errorf("json: no %s:\n%s", want, raw)
	}
	text = compactText(t, e, core.QueryRequest{Action: "callers", Query: "seed", Args: map[string]any{"depth": 2}})
	if want := "ping calls d1 (seed calls it back) |"; !strings.Contains(text, want) {
		t.Errorf("no %q:\n%s", want, text)
	}
	if one := compactText(t, e, core.QueryRequest{Action: "callers", Query: "target"}); strings.Contains(one, " via ") || strings.Contains(one, "level") {
		t.Errorf("one level answer speaks of levels:\n%s", one)
	}
}

// Level one is whole where only level two has an open call.
func TestDepthTwoSaysLevelOneIsWhole(t *testing.T) {
	e := indexed(t, map[string]string{
		"src/a.ts": `export function target() {}
export class Box {
  run() { target(); }
}
export function open(x: any) { x.run(); }
`,
	})
	text := compactText(t, e, core.QueryRequest{Action: "callers", Query: "target", Args: map[string]any{"depth": 2}})
	if !strings.Contains(text, "possible=1") || !strings.Contains(text, "; level 1 complete") {
		t.Errorf("want level 1 complete beside the possible site:\n%s", text)
	}
}

// The end line of a whole answer says what was looked at, so that nothing is
// searched again; an open one claims nothing.
func TestCompleteSaysWhatItCovered(t *testing.T) {
	e := indexed(t, map[string]string{
		"go.mod": "module ex\n\ngo 1.24\n",
		"a/a.go": "package a\n\ntype Store interface{ Put() }\n\ntype Disk struct{}\n\nfunc (Disk) Put() {}\n\nfunc Target() {}\n\nfunc Run() { Target() }\n",
	})
	for req, want := range map[*core.QueryRequest]string{
		{Action: "callers", Query: "Target"}:                                        "; index fresh; every indexed file naming it checked, tests included\n",
		{Action: "impact", Query: "Target"}:                                         "; index fresh; every indexed file naming these checked, tests included\n",
		{Action: "implementers", Query: "Store"}:                                    "; index fresh; embedded method sets counted in indexed files, tests included\n",
		{Action: "callers", Query: "Target", Args: map[string]any{"scope": "prod"}}: "; index fresh; every indexed non-test file naming it checked\n",
	} {
		if text := compactText(t, e, *req); !strings.HasSuffix(text, want) {
			t.Errorf("%s: want %q at the end:\n%s", req.Action, want, text)
		}
	}
	e = indexed(t, map[string]string{"src/a.ts": "export function target() {}\nexport function open(x: any) { x.target(); }\n"})
	if text := compactText(t, e, core.QueryRequest{Action: "callers", Query: "target"}); strings.Contains(text, "checked") {
		t.Errorf("an open answer claims coverage:\n%s", text)
	}
}

// A callee row of a constructor call says new.
func TestCalleeRowOfAConstructorSaysNew(t *testing.T) {
	e := indexed(t, map[string]string{
		"src/a.ts": "export class Disk {}\nexport function make() {}\nexport function run() {\n  make();\n  return new Disk();\n}\n",
	})
	text := compactText(t, e, core.QueryRequest{Action: "callees", Query: "run"})
	for _, want := range []string{"Disk new d1", "make calls d1"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q:\n%s", want, text)
		}
	}
}

// A class with a doc comment longer than the stored content still shows its
// declaration.
func TestSourceLineOfALongDocumentedClass(t *testing.T) {
	for name, doc := range map[string]string{
		"block": "/**\n" + strings.Repeat(" * one more line of the long description\n", 300) + " */\n",
		"line":  strings.Repeat("// one more line of the long description\n", 300),
	} {
		e := indexed(t, map[string]string{
			"src/a.ts": "export class Base {}\n" + doc + "export class Sub extends Base {}\n",
		})
		text := compactText(t, e, core.QueryRequest{Action: "implementers", Query: "Base"})
		if !strings.Contains(text, "| export class Sub extends Base {}") {
			t.Errorf("%s comment:\n%s", name, text)
		}
	}
}

// Two levels are not whole when a level one row's own answer is not: here a
// variable with two build variants, the only user of the target.
func TestDepthTwoIsOpenWhereALevelOneRowIs(t *testing.T) {
	e := indexed(t, map[string]string{
		"go.mod":       "module ex\n\ngo 1.24\n",
		"a/a.go":       "package a\n\nfunc Target() {}\n\nfunc Run() { table[0]() }\n",
		"a/t_linux.go": "package a\n\nvar table = []func(){Target}\n",
		"a/t_other.go": "//go:build !linux\n\npackage a\n\nvar table = []func(){}\n",
	})
	one := compactText(t, e, core.QueryRequest{Action: "callers", Query: "a/t_linux.go::table"})
	if strings.Contains(one, "complete; index") {
		t.Skipf("the level one answer is whole here:\n%s", one)
	}
	text := compactText(t, e, core.QueryRequest{Action: "callers", Query: "Target", Args: map[string]any{"depth": 2}})
	if strings.Contains(text, "both levels") || !strings.Contains(text, "not verified; index fresh; level 1 complete") {
		t.Errorf("two levels claimed whole:\n%s", text)
	}
}
