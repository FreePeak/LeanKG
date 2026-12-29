package core_test

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/core"
)

// The member around a "this.m()" is static, or not, or not known: the last is
// that of a member whose name is no identifier. Only a known one makes the call
// sure, when the class chain has both a static and an instance m.
func TestScriptThisCallSide(t *testing.T) {
	const instance, static, unknown = "instance", "static", "unknown"
	forms := []struct{ body, side string }{
		{`static { this.m() }`, static},
		{`static x = this.m()`, static},
		{`static f = () => { this.m() }`, static},
		{`static { [1].forEach(() => this.m()) }`, static},
		{`static y = wrap(() => this.m())`, static},
		{`static b(){this.m()}`, static},
		{`static async *g() { this.m() }`, static},
		{`static get v() { return this.m() }`, static},
		{`static set v(a) { this.m() }`, static},
		{`static #p() { this.m() }`, static},
		{`static #x = this.m()`, static},
		{`@dec() static d() { this.m() }`, static},
		{"static t() { const s = `}`; /[}]/.test(s); /* } */ this.m() }", static},
		{`static g<T>(a: T): { k: T } { return this.m() }`, static},
		{`static n() { return () => () => this.m() }`, static},
		{`static q = on ? 1 : this.m()`, static},
		{`static c() { class In { z() {} } this.m() }`, static},
		{`static o = { k: () => this.m() }`, static},
		{`use() { this.m() }`, instance},
		{`x = this.m()`, instance},
		{`f = () => this.m()`, instance},
		{`async *g() { this.m() }`, instance},
		{`get v() { return this.m() }`, instance},
		{`#p() { this.m() }`, instance},
		{`constructor() { super(); this.m() }`, instance},
		{`static z = 1; use() { this.m() }`, instance},
		{`static s() {} use() { this.m() }`, instance},
		{`use() { const me = this; me.m() }`, instance},
		{`static h = class { static k() {} }; use() { this.m() }`, instance},
		{"static a = first\n  b() { this.m() }", instance},
		{`static "s"() { this.m() }`, unknown},
		{`static [k]() { this.m() }`, unknown},
		{`static 42() { this.m() }`, unknown},
		{`static async "t"() { this.m() }`, unknown},
		{`"k"() { this.m() }`, unknown},
		{`[k] = () => this.m()`, unknown},
		{`static [k] = this.m()`, unknown},
		{"static a = first\n  \"k\"() { this.m() }", unknown},
		{`static f() { return class { g() { this.m() } } }`, unknown},
	}
	files := map[string]string{}
	for i, f := range forms {
		files[fmt.Sprintf("c%d.ts", i)] = fmt.Sprintf("export class P%d { m() {} }\nexport class S%d extends P%d { static m() {} %s }\n", i, i, i, f.body)
	}
	e := indexed(t, files)
	for i, f := range forms {
		for side, class := range map[string]string{instance: "P", static: "S"} {
			text := compactText(t, e, core.QueryRequest{Action: "callers", Query: fmt.Sprintf("c%d.ts::%s%d.m", i, class, i)})
			certain := regexp.MustCompile(fmt.Sprintf(`c%d\.ts:\d+ \S+ calls`, i)).MatchString(text)
			switch {
			case side != f.side && certain:
				t.Errorf("form %d %q: certain on the %s method\n%s", i, f.body, side, text)
			case (side == f.side || f.side == unknown) && !certain && !strings.Contains(text, "possible="):
				t.Errorf("form %d %q: the %s method leaves the call out\n%s", i, f.body, side, text)
			}
		}
	}
}

// The same with both methods in one class and all of it on one line: the answer
// about the instance method, which stands first, names no call of a static one.
func TestScriptThisCallSideOnOneLine(t *testing.T) {
	forms := []struct {
		members string
		certain []string
		not     []string
	}{
		{`a(){this.m()} static b(){this.m()}`, []string{" O0.a calls"}, []string{" O0.b calls"}},
		{`static{this.m()}`, nil, []string{" calls"}},
		{`static x=this.m()`, nil, []string{" calls"}},
		{`static y=()=>this.m();c(){this.m()}`, []string{" O3.c calls"}, []string{" O3.y calls"}},
		{`static "s"(){this.m()}`, nil, []string{" calls"}},
		{`static get v(){return this.m()}w(){this.m()}`, []string{" O5.w calls"}, []string{" O5.v calls"}},
		{`static async f(){await this.m()}`, nil, []string{" calls"}},
		{`static*g(){yield this.m()}h(){this.m()}`, []string{" O7.h calls"}, []string{" O7.g calls"}},
		{`static#p(){this.m()}#q(){this.m()}`, []string{" O8.#q calls"}, []string{" O8.#p calls"}},
		{`static r=/}/;s(){return this.m()}`, []string{" O9.s calls"}, nil},
		{"static t=`{`;u(){this.m()}", []string{" O10.u calls"}, nil},
	}
	files := map[string]string{}
	for i, f := range forms {
		files[fmt.Sprintf("o%d.ts", i)] = fmt.Sprintf("export class O%d { m(){} static m(){} %s }\n", i, f.members)
	}
	e := indexed(t, files)
	for i, f := range forms {
		text := compactText(t, e, core.QueryRequest{Action: "callers", Query: fmt.Sprintf("o%d.ts::O%d.m", i, i)})
		for _, want := range f.certain {
			if !strings.Contains(text, want) {
				t.Errorf("form %d %q: no %q\n%s", i, f.members, want, text)
			}
		}
		for _, not := range f.not {
			if strings.Contains(text, not) {
				t.Errorf("form %d %q: %q\n%s", i, f.members, not, text)
			}
		}
		if f.certain == nil && strings.Contains(text, "0, complete") && strings.Contains(f.members, `"`) {
			t.Errorf("form %d %q: closed\n%s", i, f.members, text)
		}
	}
}
