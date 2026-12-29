package jsts

// Where a name, or a member of what it holds, is given a value after it is
// declared: what a variable or a constant object was set to is then not what a
// later use of it finds.

import (
	"slices"
	"strings"
)

// assigns are the tokens that give what stands before them another value.
var assigns = map[string]bool{"=": true, "+=": true, "-=": true, "*=": true, "/=": true, "??=": true, "||=": true, "&&=": true}

// writers are the functions of Object and Reflect that write their first argument.
var writers = map[string]bool{"assign": true, "defineProperty": true, "defineProperties": true, "setPrototypeOf": true, "set": true, "deleteProperty": true}

// alias is "const same = of" in the block in: a member of same is one of of.
type alias struct {
	of string
	in span
}

// rewritten reports that name, or a member of it, is written in s by another
// token than decl.
func (p *parser) rewritten(s span, name string, decl int) bool {
	all, members := p.writtenOf(s, name, decl)
	return all || members != nil
}

// writtenOf is what s writes of name by another token than decl: all when the
// name itself, or any member of it, may get another value, else the members
// that do. A write below a member, "a.b.c = v", is one of that member.
func (p *parser) writtenOf(s span, name string, decl int) (all bool, members []string) {
	if p.writes == nil {
		p.writes = p.findWrites()
	}
	at := p.writes[name]
	i, _ := slices.BinarySearch(at, s.from)
	for ; i < len(at) && at[i] <= s.to; i++ {
		if at[i] == decl {
			continue
		}
		m := p.writtenMember(at[i])
		if m == "" {
			return true, nil
		}
		if !slices.Contains(members, m) {
			members = append(members, strings.Clone(m))
		}
	}
	return false, members
}

// writtenMembers is the members of a name that are written; all: any of them
// may be, under a key that is no name.
type writtenMembers struct {
	all     bool
	members map[string]bool
}

func (w writtenMembers) any() bool { return w.all || w.members != nil }

// membersWritten is what s writes into what name holds. A write of the name itself
// writes no member, and "call", "apply" and "bind" write none.
func (p *parser) membersWritten(s span, name string) writtenMembers {
	key := declared{s, name}
	out, ok := p.memberWrites[key]
	if ok {
		return out
	}
	if p.writes == nil {
		p.writes = p.findWrites()
	}
	at := p.writes[name]
	i, _ := slices.BinarySearch(at, s.from)
	for ; i < len(at) && at[i] <= s.to; i++ {
		k := at[i]
		if p.accessEnd(k) == k && !p.is(k-1, "(") {
			continue
		}
		if m := p.writtenMember(k); m == "" {
			out.all = true
		} else {
			if out.members == nil {
				out.members = map[string]bool{}
			}
			out.members[strings.Clone(m)] = true
		}
	}
	p.memberWrites[key] = out
	return out
}

// rewrittenMember reports that the member of name, seen at token at, is written
// in the scope of its binding, where that is an import or may be an instance.
func (p *parser) rewrittenMember(at int, name, member string) bool {
	for k := p.nest.at[at]; k >= 0; k = p.nest.parent[k] {
		p.spend(1)
		b, ok := p.scopes[p.nest.spans[k]][name]
		if !ok {
			continue
		}
		if b.Kind != Imported && !p.created[name] {
			return false
		}
		w := p.membersWritten(p.nest.spans[k], name)
		return w.all || w.members[member]
	}
	return false
}

// rebuilt reports that name, an instance of class, is given one of another class
// in s by another token than decl.
func (p *parser) rebuilt(s span, name, class string, decl int) bool {
	if p.writes == nil {
		p.writes = p.findWrites()
	}
	at := p.writes[name]
	i, _ := slices.BinarySearch(at, s.from)
	for ; i < len(at) && at[i] <= s.to; i++ {
		if k := at[i]; k != decl && k+3 < len(p.t) && assigns[p.t[k+1].text] && p.is(k+2, "new") && p.typeName(k+3) != class {
			return true
		}
	}
	return false
}

// writtenMember is the member that the write of the name at i gives another
// value, "" when it may be any member or the name itself.
func (p *parser) writtenMember(i int) string {
	// "(a as T).b = c" writes a member of a.
	if p.is(i-1, "(") && (p.is(i+1, "as") || p.is(i+1, "satisfies") || p.is(i+1, ")")) {
		i = p.end(i - 1)
	}
	for p.is(i+1, "!") {
		i++
	}
	if !p.is(i+1, ".") || !p.ident(i+2) || p.is(i+2, "__proto__") {
		return ""
	}
	return p.t[i+2].text
}

// paramDefault reports that the name at i is a parameter given a default: it
// declares a name of its own and writes none.
func (p *parser) paramDefault(i int) bool {
	if !p.is(i+1, "=") || !p.is(i-1, "(") && !p.is(i-1, ",") {
		return false
	}
	o := i - 1
	for ; o >= 0 && !p.is(o, "("); o-- {
		p.spend(1)
		switch {
		case p.is(o, ")") || p.is(o, "]") || p.is(o, "}"):
			o = p.match[o]
		case p.is(o, "[") || p.is(o, "{") || p.is(o, ";"):
			return false
		}
	}
	if o < 0 {
		return false
	}
	// A function follows its parameters with its body; "if (a = x) {" does not.
	after := p.end(o) + 1
	return p.is(after, "=>") || p.is(after, "{") && !p.is(o-1, "if") && !p.is(o-1, "for") && !p.is(o-1, "while") && !p.is(o-1, "switch") && !p.is(o-1, "await")
}

// findWrites is, by name, the tokens that name what is written. It starts at
// what gives a value (marks.writes) and goes to the name written.
func (p *parser) findWrites() map[string][]int {
	out := map[string][]int{}
	add := func(i int) { out[p.t[i].text] = append(out[p.t[i].text], i) }
	var inside []int // the written names of which a member is written
	write := func(i int) {
		if !p.ident(i) || !p.mayBeWritten(i) || p.is(i-1, ".") || p.is(i-1, "?.") ||
			p.is(i-1, "const") || p.is(i-1, "let") || p.is(i-1, "var") || p.paramDefault(i) { // declared here
			return
		}
		last := p.accessEnd(i)
		// "(a as T).b = c" writes a member of a.
		if last == i && p.is(i-1, "(") && (p.is(i+1, "as") || p.is(i+1, "satisfies") || p.is(i+1, ")")) {
			last = p.accessEnd(p.end(i - 1))
		}
		assigned := last+1 < len(p.t) && p.t[last+1].kind == tPunct && assigns[p.t[last+1].text]
		handed := p.is(i-1, "(") && (p.is(i-4, "Object") || p.is(i-4, "Reflect")) && writers[p.t[i-2].text]
		if assigned || handed || p.is(i-1, "delete") ||
			p.is(i-1, "(") && p.is(i-2, "for") && (p.is(i+1, "of") || p.is(i+1, "in")) {
			add(i)
			if handed || last != i {
				inside = append(inside, i)
			}
		}
	}
	for _, i := range p.marks.writes {
		p.spend(1)
		switch p.t[i].text {
		case "delete":
			write(i + 1)
		case "for":
			write(i + 2)
		case "Object", "Reflect":
			write(i + 4)
		default:
			if p.is(i, "=") && (p.is(i-1, "]") || p.is(i-1, "}")) {
				p.targets(p.match[i-1], i-1, add)
			}
			write(p.accessStart(i - 1))
		}
	}
	if len(inside) > 0 {
		aliases := p.aliases()
		for _, i := range inside {
			name := p.t[i].text
			for range 4 { // an alias of an alias
				k := slices.IndexFunc(aliases[name], func(a alias) bool { return a.in.from <= i && i <= a.in.to })
				if k < 0 {
					break
				}
				name = aliases[name][k].of
				out[name] = append(out[name], i)
			}
		}
	}
	for _, at := range out {
		slices.Sort(at) // the names are not added in the order written
	}
	return out
}

// aliases is, by the name declared, each "const same = of".
func (p *parser) aliases() map[string][]alias {
	out := map[string][]alias{}
	for _, d := range p.marks.decls {
		if i := d + 1; (p.is(d, "const") || p.is(d, "let") || p.is(d, "var")) && p.ident(i) && p.mayBeWritten(i) {
			eq := i + 1
			if p.is(eq, ":") {
				eq = p.typeEnd(eq + 1)
			}
			if p.is(eq, "=") && p.ident(eq+1) && p.whole(eq+1) {
				out[p.t[i].text] = append(out[p.t[i].text], alias{p.t[eq+1].text, p.block(i)})
			}
		}
	}
	return out
}

// accessStart is the name that the access ending at e starts at, -1 when there
// is none: accessEnd backwards, a type cast in parentheses aside.
func (p *parser) accessStart(e int) int {
	for e >= 0 {
		p.spend(1)
		switch {
		case p.is(e, "!"):
			e--
		case p.is(e, "]"):
			e = p.match[e] - 1
		case p.ident(e) && p.is(e-1, "."):
			e -= 2
		case p.ident(e):
			return e
		case p.is(e, ")") && p.match[e] >= 0:
			return p.match[e] + 1
		default:
			return -1
		}
	}
	return -1
}

// mayBeWritten rules out most names at the cost of a look at each neighbour.
func (p *parser) mayBeWritten(i int) bool {
	if i > 0 && (p.t[i-1].text == "(" || p.t[i-1].text == "delete") {
		return true
	}
	if i+1 >= len(p.t) {
		return false
	}
	switch next := p.t[i+1].text; next {
	case ".", "[", "!":
		return true
	default:
		return p.t[i+1].kind == tPunct && assigns[next]
	}
}

// accessEnd is the last token of "a.b[c]!", which starts at the name at i.
func (p *parser) accessEnd(i int) int {
	for {
		p.spend(1)
		switch {
		case p.is(i+1, ".") && p.ident(i+2):
			i += 2
		case p.is(i+1, "["):
			i = p.end(i + 1)
		case p.is(i+1, "!"):
			i++
		default:
			return i
		}
	}
}

// closesCondition reports the ")" of "if (…)", "while (…)" or "for (…)".
func (p *parser) closesCondition(i int) bool {
	if !p.is(i, ")") || p.match[i] < 1 {
		return false
	}
	k := p.match[i] - 1
	return p.is(k, "if") || p.is(k, "while") || p.is(k, "for") || p.is(k, "await") && p.is(k-1, "for")
}

// selfWritten is the names that the code of the object at open sets as "this.x":
// the member x is then not what the object was written with.
func (p *parser) selfWritten(open int) (names []string) {
	at, _ := slices.BinarySearch(p.marks.this, open+1)
	for close := p.end(open); at < len(p.marks.this) && p.marks.this[at]+3 < close; at++ {
		p.spend(1)
		if k := p.marks.this[at]; p.is(k+1, ".") && p.ident(k+2) && p.t[k+3].kind == tPunct && assigns[p.t[k+3].text] {
			names = append(names, p.t[k+2].text)
		}
	}
	return names
}

// targets adds the names that the pattern from open to close assigns. A
// declaration, a type and an index of a value are no such pattern.
func (p *parser) targets(open, close int, add func(int)) {
	if open < 0 {
		return
	}
	if i := open - 1; i >= 0 && !p.is(i, ";") && !p.is(i, "{") && !p.is(i, "}") && !p.is(i, "(") && !p.is(i, ",") &&
		!p.is(i, "else") && !p.is(i, "do") && !p.closesCondition(i) {
		return
	}
	for k := open + 1; k < close; k++ {
		p.spend(1)
		if p.ident(k) && !p.is(k-1, ".") && !p.is(k+1, ":") {
			add(k)
		}
	}
}
