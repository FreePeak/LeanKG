//go:build tstree

package tstree

import (
	"context"
	"fmt"
	"slices"
	"testing"
)

func defLines(t *testing.T, lang, src string) []string {
	t.Helper()
	defs, err := Extract(context.Background(), []byte(src), lang)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, d := range defs {
		out = append(out, fmt.Sprintf("%s %s:%d", d.Kind, d.Name, d.StartLine))
	}
	return out
}

// Every overload is its own definition; only a language that declares a member
// apart from defining it merges the two.
func TestOverloadsAreKept(t *testing.T) {
	for _, tc := range []struct {
		lang, src string
		want      []string
	}{
		{"java", "class A {\n  private A(int x) {}\n  public A() {}\n  void f() {}\n  void f(int x) {}\n}\n",
			[]string{"type A:1", "constructor A:2", "constructor A:3", "method f:4", "method f:5"}},
		{"kotlin", "class A {\n  fun f() {}\n  fun f(a: Int) {}\n}\n",
			[]string{"type A:1", "function f:2", "function f:3"}},
		{"swift", "class A {\n  init() {}\n  init(x: Int) {}\n  func f() {}\n  func f(x: Int) {}\n}\nprotocol P {\n  func g()\n  init(y: Int)\n}\n",
			[]string{"type A:1", "constructor init:2", "constructor init:3", "function f:4", "function f:5", "type P:7", "function g:8", "constructor init:9"}},
		{"objc", "@interface A\n- (void)run;\n@end\n@implementation A\n- (void)run {\n}\n@end\n",
			[]string{"type A:4", "method run:5"}},
	} {
		if got := defLines(t, tc.lang, tc.src); !slices.Equal(got, tc.want) {
			t.Errorf("%s: defs = %q, want %q", tc.lang, got, tc.want)
		}
	}
}
