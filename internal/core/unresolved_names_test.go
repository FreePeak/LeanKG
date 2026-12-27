package core_test

import (
	"context"
	"slices"
	"strings"
	"testing"
)

// In Java, Kotlin, Swift, Objective-C and Dart a call that no edge accounts for,
// from whatever folder, is listed as possible. Declarations, comments and
// strings are no calls, and an interpolated expression is one.
func TestCallersListUnresolvedCallsByName(t *testing.T) {
	e := engineOver(t, map[string]string{
		"lib/A.java": "public class A {\n    public void reload() {}\n}\n",
		"lib/Z.java": "public class Z {\n    void near(A a) {\n        a.reload();\n    }\n}\n",
		"app/B.java": `public class B {
    void go(A a) {
        // a.reload() is prose
        String s = "a.reload()";
        a.reload();
        Runnable r = a::reload;
    }

    public void reload() {}

    List<String> reload(int n) { return null; }
}
`,
		"app/K.kt": `fun use(a: A) {
    val s = "${a.reload()} $reload"
    /* a.reload() /* nested */ a.reload() */
    other(a::reload)
}

fun String.reload() {}
`,
		"lib/E.swift": "class E {\n    func rebuild() {}\n}\n",
		"app/F.swift": `func go(e: E) {
    let s = "\(e.rebuild())"
    e.rebuild {
    }
    run(e.rebuild)
    // e.rebuild()
}

private func rebuild() {}
`,
		"lib/G.m": "@implementation G\n- (void)loadItem:(int)a count:(int)b {\n}\n- (void)ping {\n}\n@end\n",
		"app/H.m": `@implementation H
- (void)ping {
    [g loadItem:1
          count:2];
    [g ping];
    SEL s = @selector(loadItem:count:);
}
@end
`,
		"lib/i.dart": "class I {\n  void repaint() {}\n}\n",
		"app/j.dart": `void go(I i) {
  final s = 'repaint() ${i.repaint()}';
  button(onPressed: i.repaint);
  i.repaint<int>();
  // i.repaint();
}

class K {
  void repaint() {}
  String? repaint(int n) => null;
}
`,
	})
	// The regex tier and the tree-sitter tier name some of these differently.
	for _, c := range []struct {
		symbols []string
		want    []string
	}{
		{[]string{"lib/A.java::A.reload", "lib/A.java::reload"}, []string{"app/B.java:5", "app/B.java:6", "app/K.kt:2", "app/K.kt:4"}},
		{[]string{"lib/E.swift::E.rebuild", "lib/E.swift::rebuild"}, []string{"app/F.swift:2", "app/F.swift:3", "app/F.swift:5"}},
		{[]string{"lib/G.m::G.loadItem:count:", "lib/G.m::void.loadItem"}, []string{"app/H.m:3", "app/H.m:6"}},
		{[]string{"lib/G.m::G.ping", "lib/G.m::void.ping"}, []string{"app/H.m:5"}},
		{[]string{"lib/i.dart::I.repaint", "lib/i.dart::repaint"}, []string{"app/j.dart:2", "app/j.dart:3", "app/j.dart:4"}},
	} {
		res, err := e.Relations(context.Background(), "callers", c.symbols[0], 0, 0, "")
		if err != nil {
			res, err = e.Relations(context.Background(), "callers", c.symbols[1], 0, 0, "")
		}
		if err != nil {
			t.Errorf("%q: %v", c.symbols, err)
			continue
		}
		var got []string
		for _, p := range res.Possible {
			site, _, _ := strings.Cut(p, " | ")
			got = append(got, site)
		}
		slices.Sort(got)
		if !slices.Equal(got, c.want) || !res.Unverified {
			t.Errorf("%s: possible = %q, unverified = %v; want %q", res.Seed, got, res.Unverified, c.want)
		}
	}
}
