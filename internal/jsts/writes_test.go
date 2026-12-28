package jsts

import (
	"slices"
	"testing"
)

// A member of a name set from a call is that of the call only when the file does
// not write the name, or that member of it, in any of the ways there are.
func TestWrittenNames(t *testing.T) {
	// The member each statement gives another value, "" when it may be any.
	writes := map[string]string{
		"a.save = x": "save", "a!.save = x": "save", "a[0].save = x": "", "a.b![c.d] += x": "b",
		"a.b ||= x": "b", "(a as T).save = x": "save", "(a satisfies T).b.save ??= x": "b",
		"(a) = x": "", "f(a).save = x": "save", "a.__proto__ = x": "",
		"a = x": "", ";[a, b] = x": "", "({ a } = x)": "", ";[a.save] = x": "save", "if (q) [a] = x": "",
		"for (a of x) {}": "", "for (a in x) {}": "", "if (a = x) {}": "", "while (a = x) {}": "",
		"f(a = x)":      "",
		"delete a.save": "save", "delete a[x]": "",
		"Object.assign(a, x)": "", "Object.assign(a.b, x)": "b", "Reflect.set(a, 'save', x)": "",
		"const same = a; same.save = x": "save", "const same = a; const again = same; delete again.save": "save",
	}
	reads := []string{
		"a.save", "a.save == x", "a?.save.x", "x.a.save = 1", "x = a.save", "x[a] = 1",
		"x.assign(a)", "Object.keys(a)", "for (const b of a) {}", "const same = a; same = x",
		// A parameter given a default is a name of its own.
		"const g = (a = x) => a", "const g = (q, a = x) => { a }", "const o = { m(a = x) {} }",
	}
	ofTheCall := func(statement, member string) (of bool) {
		src := "function run(x) {\n\tconst a = make()\n\ta." + member + "()\n\t" + statement + "\n}\n"
		f := Parse([]byte(src), false, true)
		for _, r := range f.Refs {
			if r.Name == member && r.Line == 3 {
				of = r.Bind.Made > 0 && !slices.Contains(f.Exprs[r.Bind.Made-1].Written, member)
			}
		}
		return of
	}
	for s, member := range writes {
		if member == "" {
			if ofTheCall(s, "run") || ofTheCall(s, "save") {
				t.Errorf("%q: a member is still that of the call", s)
			}
			continue
		}
		if ofTheCall(s, member) {
			t.Errorf("%q: %s is still that of the call", s, member)
		}
		if !ofTheCall(s, "run") {
			t.Errorf("%q: another member is not that of the call", s)
		}
	}
	for _, s := range reads {
		if !ofTheCall(s, "run") || !ofTheCall(s, "save") {
			t.Errorf("%q: read as a write", s)
		}
	}
}
