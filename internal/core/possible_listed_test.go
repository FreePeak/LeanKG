package core_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/core"
)

// farEngine holds one method with a certain caller and 16 possible ones: two in
// its own package, two in a package that imports it and twelve elsewhere.
func farEngine(t *testing.T) *core.Engine {
	t.Helper()
	open := func(pkg, imports string) string {
		return "package " + pkg + "\n\n" + imports + "func one(m map[string]any) {\n\tfor _, v := range wrap(m) {\n\t\tv.Answer()\n\t\tv.Answer()\n\t}\n}\n"
	}
	files := map[string]string{
		"go.mod": "module ex\n\ngo 1.24\n",
		"z/a.go": "package z\n\ntype Engine struct{}\n\nfunc (e *Engine) Answer() int { return 1 }\n\nfunc direct(e *Engine) { e.Answer() }\n",
		"z/b.go": open("z", ""),
		"y/y.go": open("y", "import \"ex/z\"\n\nvar _ = z.Engine{}\n\n"),
	}
	for i := range 6 {
		files[fmt.Sprintf("c%d/c.go", i)] = open(fmt.Sprintf("c%d", i), "")
	}
	return indexed(t, files)
}

// possibleAt is the "file:line" of the possible sites of an answer.
func possibleAt(text string) string {
	var out []string
	for _, l := range strings.Split(text, "\n") {
		if at, _, ok := strings.Cut(l, " possible | "); ok {
			// The row may name the declaration after the position.
			at, _, _ = strings.Cut(at, " ")
			out = append(out, at)
		} else if at, ok := strings.CutSuffix(l, " possible"); ok {
			// An impact row names the lines of one file: "file:5,6".
			out = append(out, strings.ReplaceAll(at, ",", " :"))
		}
	}
	return strings.Join(out, " ")
}

// A list that fits names every possible site; one that does not names the near
// ones and counts the far ones, which share only the name.
func TestPossibleSitesThatDoNotFitAreTheNearOnes(t *testing.T) {
	e := farEngine(t)
	const near = "z/b.go:5 :6 y/y.go:9 :10"
	req := core.QueryRequest{Action: "callers", Query: "z/a.go::Engine.Answer"}
	text := compactText(t, e, req)
	if at := possibleAt(text); !strings.HasPrefix(at, near+" c0/c.go:5 :6 ") || len(strings.Fields(at)) != 16 ||
		!strings.HasPrefix(text, "z/a.go:7 direct calls") || strings.Contains(text, "not listed") || !strings.Contains(text, `":n" = file above`) {
		t.Errorf("a list that fits:\n%s", text)
	}

	const far = "(12 far sites, in 6 files, share only the name; limit=17 lists all)\n"
	for _, action := range []string{"callers", "impact"} {
		for _, limit := range []int{1, 12} {
			text = compactText(t, e, core.QueryRequest{Action: action, Query: req.Query, Limit: limit})
			if possibleAt(text) != near || !strings.Contains(text, far) || !strings.Contains(text, "possible=16") || strings.Contains(text, "complete") {
				t.Errorf("%s limit=%d:\n%s", action, limit, text)
			}
		}
	}
	req.Limit = 17
	if text = compactText(t, e, req); len(strings.Fields(possibleAt(text))) != 16 || strings.Contains(text, "not listed") {
		t.Errorf("limit=17 does not list all:\n%s", text)
	}

	// The token budget drops the far sites first, then near ones, then rows.
	req.Limit, req.Args = 0, map[string]any{"token_budget": 100}
	text = compactText(t, e, req)
	if possibleAt(text) != near || !strings.Contains(text, "(12 far sites, in 6 files, share only the name; token_budget=") {
		t.Errorf("budget of 100:\n%s", text)
	}
	req.Args = map[string]any{"token_budget": 70}
	if text = compactText(t, e, req); !strings.Contains(text, "z/a.go:7 direct") || possibleAt(text) == near {
		t.Errorf("budget of 70:\n%s", text)
	}
	// Cut by the limit and too big for the budget, the call names both.
	req.Limit, req.Args = 12, map[string]any{"token_budget": 100}
	if text = compactText(t, e, req); !strings.Contains(text, "limit=17 token_budget=") {
		t.Errorf("limit and budget:\n%s", text)
	}

	// The structured answer lists what fits, far sites too: its fields only grow.
	for limit, want := range map[int]int{0: 16, 12: 11} {
		out, err := e.Query(context.Background(), core.QueryRequest{Action: "callers", Query: req.Query, Limit: limit})
		if err != nil {
			t.Fatal(err)
		}
		g, _ := out["guidance"].(string)
		if got := out["possible_callers"].([]string); len(got) != want || out["possible_total"] != 16 ||
			strings.Contains(g, "(5 far sites, in 3 files, share only the name; limit=17 lists all)") != (want == 11) {
			t.Errorf("json limit=%d: %d of %v, %q", limit, len(got), out["possible_total"], g)
		}
	}
}

// At most 30 near sites are listed, and a language whose imports the index does
// not hold counts only its own directory as near.
func TestNearSitesAreCappedAndScriptNearIsTheDirectory(t *testing.T) {
	calls := func(n int) string { return strings.Repeat("\t\tv.Answer()\n", n) }
	open := func(pkg string, n int) string {
		return "package " + pkg + "\n\nfunc one(m map[string]any) {\n\tfor _, v := range wrap(m) {\n" + calls(n) + "\t}\n}\n"
	}
	files := map[string]string{
		"go.mod":         "module ex\n\ngo 1.24\n",
		"z/a.go":         "package z\n\ntype Engine struct{}\n\nfunc (e *Engine) Answer() int { return 1 }\n\nfunc direct(e *Engine) { e.Answer() }\n",
		"z/b.go":         open("z", 40),
		"web/a/x.ts":     "export class Bar { pour() {} }\n",
		"web/a/y.ts":     "export function near(x: any) { x.pour() }\n",
		"web/b/imp.ts":   "import { Bar } from '../a/x'\nexport function far(x: any) { x.pour() }\n",
		"web/c/other.ts": "export function more(x: any) {\n" + strings.Repeat("  x.pour()\n", 12) + "}\n",
	}
	for i := range 6 {
		files[fmt.Sprintf("c%d/c.go", i)] = open(fmt.Sprintf("c%d", i), 2)
	}
	e := indexed(t, files)
	text := compactText(t, e, core.QueryRequest{Action: "callers", Query: "z/a.go::Engine.Answer"})
	if len(strings.Fields(possibleAt(text))) != 30 ||
		!strings.Contains(text, "(22 more possible sites not listed, 12 of them far, in 6 files, sharing only the name; limit=53 lists all)\n") {
		t.Errorf("cap:\n%s", text)
	}
	text = compactText(t, e, core.QueryRequest{Action: "callers", Query: "web/a/x.ts::Bar.pour", Limit: 1})
	if possibleAt(text) != "web/a/y.ts:1" || !strings.Contains(text, "(13 more in other files; limit=14 lists all)") {
		t.Errorf("script:\n%s", text)
	}
}
