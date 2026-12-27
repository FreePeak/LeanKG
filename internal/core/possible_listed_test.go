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

// Every possible site is listed under the row limit, certain rows first, the
// nearest files before the others, a repeated path left out.
func TestPossibleSitesAreListedInFull(t *testing.T) {
	e := farEngine(t)
	req := core.QueryRequest{Action: "callers", Query: "z/a.go::Engine.Answer"}
	text := compactText(t, e, req)
	lines := strings.Split(strings.TrimSpace(text), "\n")
	var possible []string
	for _, l := range lines {
		if at, _, ok := strings.Cut(l, " possible | "); ok {
			possible = append(possible, at)
		}
	}
	want := []string{"z/b.go:5", ":6", "y/y.go:9", ":10", "c0/c.go:5", ":6"}
	if len(possible) != 16 || strings.Join(possible[:6], " ") != strings.Join(want, " ") {
		t.Errorf("possible sites = %v, want 16 starting %v\n%s", possible, want, text)
	}
	if !strings.HasPrefix(lines[0], "z/a.go:7 direct calls") {
		t.Errorf("certain row is not first:\n%s", text)
	}
	if strings.Contains(text, "not listed") || !strings.Contains(text, `":n" = file above`) {
		t.Errorf("want a whole list and the legend:\n%s", text)
	}

	// Cut by the limit, the answer names the limit that lists all of it, and
	// that limit does.
	req.Limit = 12
	text = compactText(t, e, req)
	if !strings.Contains(text, "(5 more possible sites not listed; limit=17 lists all)\n") {
		t.Errorf("cut list does not say how to list all:\n%s", text)
	}
	req.Limit = 17
	if text = compactText(t, e, req); strings.Contains(text, "not listed") || strings.Count(text, " possible | ") != 16 {
		t.Errorf("limit=17 does not list all:\n%s", text)
	}

	// Past the limit, the first ten are listed still.
	req.Limit = 1
	if text = compactText(t, e, req); strings.Count(text, " possible | ") != 10 {
		t.Errorf("want the floor of 10:\n%s", text)
	}

	// The token budget cuts possible sites before certain rows.
	req.Limit, req.Args = 0, map[string]any{"token_budget": 120}
	text = compactText(t, e, req)
	if !strings.Contains(text, "z/a.go:7 direct") || !strings.Contains(text, "possible sites not listed; token_budget=") {
		t.Errorf("budget cut:\n%s", text)
	}

	out, err := e.Query(context.Background(), core.QueryRequest{Action: "callers", Query: "z/a.go::Engine.Answer"})
	if err != nil {
		t.Fatal(err)
	}
	if got := out["possible_callers"].([]string); len(got) != 16 || out["possible_total"] != 16 {
		t.Errorf("json possible_callers = %d of %v", len(got), out["possible_total"])
	}
}
