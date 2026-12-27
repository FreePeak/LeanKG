//go:build tstree

package tstree

import (
	"context"
	"strings"
	"testing"
)

// The C parser ignores a cancelled context while it recovers from deep
// nesting, so such input must never reach it.
func TestParseRefusesInputThatHangsTheParser(t *testing.T) {
	ctx := context.Background()
	for _, lang := range []string{"java", "kotlin", "swift", "objc", "dart"} {
		for _, opener := range []string{"[", "(", "{", "a(", "x<"} {
			if _, err := Extract(ctx, []byte(strings.Repeat(opener, 100_000)), lang); err == nil {
				t.Errorf("%s %q x100000: parsed, want an error", lang, opener)
			}
		}
		if _, err := Extract(ctx, []byte("a\x00b"), lang); err == nil {
			t.Errorf("%s: binary input parsed, want an error", lang)
		}
		if _, err := ExtractCalls(ctx, []byte(strings.Repeat("[", 100_000)), lang); err == nil && lang == "objc" {
			t.Errorf("%s: calls of deep input parsed, want an error", lang)
		}
	}
}

// Brackets quoted on a line are text; a quote that does not close there is not.
func TestParseCountsNoQuotedBrackets(t *testing.T) {
	quoted := "class A { String[] s = {" + strings.Repeat(`"Pick<(\"(", '{', `, 2000) + "}; }\n"
	if _, err := Extract(context.Background(), []byte(quoted), "java"); err != nil {
		t.Errorf("quoted brackets: %v", err)
	}
	for _, open := range []string{`"`, `'`, `\"`} {
		if _, err := Extract(context.Background(), []byte("x = "+open+strings.Repeat("[", 100_000)), "kotlin"); err == nil {
			t.Errorf("after %s: parsed, want an error", open)
		}
	}
}

// Comparisons and many sibling brackets are not nesting.
func TestParseAcceptsOrdinaryInput(t *testing.T) {
	src := "class A {\n" + strings.Repeat("  boolean f(int a) { return a<1 && g(List.<String>of()); }\n", 3000) + "}\n"
	defs, err := Extract(context.Background(), []byte(src), "java")
	if err != nil || len(defs) == 0 {
		t.Fatalf("defs = %d, err = %v", len(defs), err)
	}
}
