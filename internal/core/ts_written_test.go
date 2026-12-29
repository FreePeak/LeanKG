package core_test

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/core"
)

// certainFrom reports that the answer has a certain row of the file.
func certainFrom(text, file string) bool {
	return regexp.MustCompile(`(^|\n)` + regexp.QuoteMeta(file) + `:\d+ \S+ calls`).MatchString(text)
}

// A block "var" that declares a parameter again gives it an instance only where
// the block runs.
func TestScriptBlockVarOfParameter(t *testing.T) {
	const set = "if (!x) { var x = new B() } x.m()"
	forms := []struct {
		code    string
		certain bool
	}{
		{"function f(x) { SET }", false},
		{"const f = (x) => { SET }", false},
		{"class K { run(x) { SET } }", false},
		{"const o = { run(x) { SET } }", false},
		{"async function* f(a, x) { for (;;) { var x = new B(); break } x.m() }", false},
		{"function f({ a }, x = 1) { try { var x = new B() } catch {} x.m() }", false},
		{"function f(x: A) { SET }", false},
		{"function f(...x) { SET }", false},
		{"function f(x?) { switch (o) { case 1: var x = new B() } x.m() }", false},
		{"class K { set v(x) { SET } }", false},
		{"function f({ x }) { SET }", false},
		{"const f = async (x): Promise<void> => { SET }", false},
		{"function f(x) { if (!x) { var x = make() } x.m() }\nfunction make() { return new B() }", false},
		{"function f(x) { var x = new B(); x.m() }", true},
		{"function f(x) { if (!x) { var x = new B(); x.m() } }", true},
		{"function f(x: B) { SET }", true},
		{"function f(y) { if (!y) { var x = new B() } x.m() }", true},
		{"function g(x) {}\nfunction f() { if (o) { var x = new B() } x.m() }", true},
	}
	files := map[string]string{"m.ts": tsTwoShapes}
	for i, f := range forms {
		files[fmt.Sprintf("u%d.ts", i)] = "import { A, B } from './m'\n" + strings.ReplaceAll(f.code, "SET", set) + "\n"
	}
	text := compactText(t, indexed(t, files), core.QueryRequest{Action: "callers", Query: "m.ts::B.m", Limit: 200})
	for i, f := range forms {
		if certainFrom(text, fmt.Sprintf("u%d.ts", i)) != f.certain {
			t.Errorf("form %d %q: want certain %v", i, f.code, f.certain)
		}
	}
	if t.Failed() {
		t.Log(text)
	}
}

// An instance whose member is written, in the file that declares it or that
// calls it, is possible for the calls.
func TestScriptInstanceWithWrittenMember(t *testing.T) {
	written := []string{
		"own.m = () => {}",
		`own["m"] = () => {}`,
		"Object.assign(own, { m() {} })",
		"delete own.m",
		`Object.defineProperty(own, "m", { value: 1 })`,
		"(own as any).m = 1",
		"own!.m = f",
		`Reflect.set(own, "m", f)`,
		"const same = own; same.m = f",
		";[own.m] = [f]",
		"own.m ??= f",
		"Object.defineProperties(own, {})",
		"export function patch() { own[key] = f }",
	}
	kept := []string{
		"own.other = 1",
		"go.call(own)",
		"go.bind(own)()",
		"go.apply(own, [])",
		"Object.assign({}, own)",
		"own.m.name",
		`const s = "own.m = 1"`,
		"// own.m = 1",
		"own.mm = 1",
		"other.own.m = 1",
	}
	forms := append(append([]string{}, written...), kept...)
	files := map[string]string{"b.ts": "export class Base { m() {} }\n"}
	for i, f := range forms {
		files[fmt.Sprintf("app%d.ts", i)] = fmt.Sprintf("import { Base } from './b'\nexport const own = new Base()\n%s\nexport function here() { own.m() }\n", f)
		files[fmt.Sprintf("far%d.ts", i)] = fmt.Sprintf("import { own } from './app%d'\nexport function far() { own.m() }\n", i)
		files[fmt.Sprintf("decl%d.ts", i)] = "import { Base } from './b'\nexport const own = new Base()\n"
		files[fmt.Sprintf("use%d.ts", i)] = fmt.Sprintf("import { own } from './decl%d'\n%s\nexport function a() { own.m() }\n", i, f)
		files[fmt.Sprintf("local%d.ts", i)] = fmt.Sprintf("import { Base } from './b'\nexport function a() {\n  const own = new Base()\n  %s\n  own.m()\n}\n", strings.TrimPrefix(f, "export "))
	}
	text := compactText(t, indexed(t, files), core.QueryRequest{Action: "callers", Query: "b.ts::Base.m", Limit: 500})
	for i, f := range forms {
		for _, file := range []string{"app", "far", "use", "local"} {
			name := fmt.Sprintf("%s%d.ts", file, i)
			// A write here may cost a third file its certain row: only that is allowed.
			if file == "far" && i >= len(written) {
				continue
			}
			if got, want := certainFrom(text, name), i >= len(written); got != want {
				t.Errorf("%s %q: certain %v, want %v", name, f, got, want)
			}
		}
	}
	if t.Failed() {
		t.Log(text)
	}
}

// A write of a member in any indexed file leaves the answer open.
func TestScriptInstanceWrittenByThirdFile(t *testing.T) {
	for name, patch := range map[string]string{
		"assigned":  "import { own } from './app'\nexport function patch(f: any) { own.m = f }\n",
		"deleted":   "import { own } from './app'\nexport function patch() { delete (own as any).m }\n",
		"namespace": "import * as ns from './app'\nexport function patch(f: any) { ns.own.m = f }\n",
		"at top":    "import { own as held } from './app'\nheld.m = () => {}\n",
	} {
		t.Run(name, func(t *testing.T) {
			e := indexed(t, map[string]string{
				"b.ts":     "export class Base { m() {} }\n",
				"app.ts":   "import { Base } from './b'\nexport const own = new Base()\n",
				"use.ts":   "import { own } from './app'\nexport function a() { own.m() }\n",
				"patch.ts": patch,
			})
			text := compactText(t, e, core.QueryRequest{Action: "callers", Query: "b.ts::Base.m"})
			if strings.Contains(text, ", complete") || !strings.Contains(text, " a calls") {
				t.Errorf("want the call, and no complete:\n%s", text)
			}
		})
	}
}
