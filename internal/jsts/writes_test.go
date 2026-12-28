package jsts

import "testing"

// A member of a name set from a call is that of the call only when the file does
// not write the name, or a member of it, in any of the ways there are.
func TestWrittenNames(t *testing.T) {
	writes := []string{
		"a.save = x", "a!.save = x", "a[0].save = x", "a.b![c.d] += x", "a.b ||= x",
		"(a as T).save = x", "(a satisfies T).b.save ??= x", "(a) = x", "f(a).save = x",
		"a = x", ";[a, b] = x", "({ a } = x)", ";[a.save] = x", "if (q) [a] = x",
		"for (a of x) {}", "for (a in x) {}",
		"delete a.save", "delete a[x]",
		"Object.assign(a, x)", "Object.assign(a.b, x)", "Reflect.set(a, 'save', x)",
		"const same = a; same.save = x", "const same = a; const again = same; delete again.save",
	}
	reads := []string{
		"a.save", "a.save == x", "a?.save.x", "x.a.save = 1", "x = a.save", "x[a] = 1",
		"x.assign(a)", "Object.keys(a)", "for (const b of a) {}", "const same = a; same = x",
	}
	for _, c := range []struct {
		statements []string
		written    bool
	}{{writes, true}, {reads, false}} {
		for _, s := range c.statements {
			src := "function run(x) {\n\tconst a = make()\n\ta.run()\n\t" + s + "\n}\n"
			made := false
			for _, r := range Parse([]byte(src), false, true).Refs {
				if r.Name == "run" && r.Line == 3 {
					made = r.Bind.Made > 0
				}
			}
			if made == c.written {
				t.Errorf("%q: written %v, want %v", s, !made, c.written)
			}
		}
	}
}
