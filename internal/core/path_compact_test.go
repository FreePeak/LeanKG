package core_test

import (
	"context"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/core"
)

// path answers in one line per call, at the depth a real chain has.
func TestPathAnswersOneLinePerCall(t *testing.T) {
	e := indexed(t, map[string]string{
		"go.mod": "module ex\n\ngo 1.24\n",
		"a/a.go": "package a\n\nimport \"ex/b\"\n\nfunc Run() {\n\tstep1()\n}\n\nfunc step1() { step2() }\nfunc step2() { step3() }\nfunc step3() { step4() }\nfunc step4() { step5() }\nfunc step5() { step6() }\nfunc step6() {\n\tb.End() // last\n}\n",
		"b/b.go": "package b\n\nfunc End() {}\n\nfunc Alone() {}\n",
	})
	path := func(from, to string, args map[string]any) string {
		if args == nil {
			args = map[string]any{}
		}
		args["to"] = to
		return compactText(t, e, core.QueryRequest{Action: "path", Query: from, Args: args})
	}
	want := "a/a.go:6 Run -> step1 | step1()\n" +
		"a/a.go:9 step1 -> step2 | func step1() { step2() }\n" +
		"a/a.go:10 step2 -> step3 | func step2() { step3() }\n" +
		"a/a.go:11 step3 -> step4 | func step3() { step4() }\n" +
		"a/a.go:12 step4 -> step5 | func step4() { step5() }\n" +
		"a/a.go:13 step5 -> step6 | func step5() { step6() }\n" +
		"a/a.go:15 step6 -> b/b.go::End | b.End() // last\n" +
		"-- path of a/a.go::Run to b/b.go::End: 7 hops, complete; index fresh\n"
	if got := path("Run", "End", nil); got != want {
		t.Errorf("path:\n%s\nwant:\n%s", got, want)
	}

	for name, c := range map[string]struct {
		got  string
		want []string
	}{
		"depth": {path("Run", "End", map[string]any{"depth": 3}),
			[]string{"no path within depth 3", "args.depth up to 32", ", cut (depth 3)"}},
		"nowhere": {path("Run", "Alone", nil),
			[]string{"no path: a/a.go::Run leads to 7 symbols (one of the furthest: b/b.go::End)", "nothing leads to b/b.go::Alone", ", not verified"}},
		"reverse": {path("step6", "Run", nil),
			[]string{"only the reverse exists", "a/a.go:6 Run -> step1 |"}},
		"unknown": {path("Run", "Nope", nil), []string{"-- not found: Nope"}},
	} {
		for _, w := range c.want {
			if !strings.Contains(c.got, w) {
				t.Errorf("%s lacks %q:\n%s", name, w, c.got)
			}
		}
	}

	out, err := e.Query(context.Background(), core.QueryRequest{Action: "path", Query: "a/a.go::Run", Args: map[string]any{"to": "b/b.go::End"}})
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := out["path"].([]string); len(got) != 8 {
		t.Errorf("json path = %v", out["path"])
	}
}
