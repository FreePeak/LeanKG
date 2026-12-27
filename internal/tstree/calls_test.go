//go:build tstree

package tstree

import (
	"context"
	"slices"
	"strconv"
	"testing"
)

// The calls come from the parse tree: a comment and a string hold none, and
// every grammar spells them its own way.
func TestExtractCalls(t *testing.T) {
	for lang, c := range map[string]struct {
		src  string
		want []string
	}{
		"java": {
			"class A {\n  void f() {\n    one(\"no()\"); // no()\n    a.two();\n    new Three<>();\n    run(a::four);\n    super.zero();\n  }\n}\n",
			[]string{"one:3", "two:4", "Three:5", "run:6", "four:6"},
		},
		"kotlin": {
			"fun f() {\n  one(\"${two()}\")\n  a?.three<Int>()\n  Four { }\n  run(a::five)\n  // no()\n}\n",
			[]string{"one:2", "two:2", "three:3", "Four:4", "run:5", "five:5"},
		},
		"swift": {
			"func f() {\n  one(\"\\(two())\")\n  self?.three()\n  Four { }\n  try await five()\n}\n",
			[]string{"one:2", "two:2", "three:3", "Four:4", "five:5"},
		},
		"dart": {
			"class A {\n  void f() {\n    one(1);\n    a?.two<int>();\n    const Three();\n    c..four();\n    await j.five();\n    new Six.seven();\n    super.zero();\n  }\n}\n",
			[]string{"one:3", "two:4", "Three:5", "four:6", "five:7", "Six:8", "seven:8"},
		},
		"objc": {
			"@implementation A\n- (void)f {\n  [a one:1 two:2];\n  three(3);\n}\n@end\n",
			[]string{"one:two::3", "three:4"},
		},
	} {
		calls, err := ExtractCalls(context.Background(), []byte(c.src), lang)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, call := range calls {
			got = append(got, call.Callee+":"+strconv.Itoa(call.Line))
		}
		slices.Sort(got)
		slices.Sort(c.want)
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: calls = %q, want %q", lang, got, c.want)
		}
	}
}
