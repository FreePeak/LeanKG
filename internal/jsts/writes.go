package jsts

// Where a name, or a member of what it holds, is given a value after it is
// declared: what a variable or a constant object was set to is then not what a
// later use of it finds.

import "slices"

// assigns are the tokens that give what stands before them another value.
var assigns = map[string]bool{"=": true, "+=": true, "-=": true, "*=": true, "/=": true, "??=": true, "||=": true, "&&=": true}

// writers are the functions of Object and Reflect that write their first argument.
var writers = map[string]bool{"assign": true, "defineProperty": true, "defineProperties": true, "setPrototypeOf": true, "set": true, "deleteProperty": true}

// alias is "const same = of" in the block in: a member of same is one of of.
type alias struct {
	of string
	in span
}

// rewritten reports that name is written in s by another token than decl.
func (p *parser) rewritten(s span, name string, decl int) bool {
	if p.writes == nil {
		p.writes = p.findWrites()
	}
	at := p.writes[name]
	i, _ := slices.BinarySearch(at, s.from)
	for ; i < len(at) && at[i] <= s.to; i++ {
		if at[i] != decl {
			return true
		}
	}
	return false
}

// findWrites is, by name, the tokens that name what is written.
func (p *parser) findWrites() map[string][]int {
	out := map[string][]int{}
	add := func(i int) { out[p.t[i].text] = append(out[p.t[i].text], i) }
	aliases := map[string][]alias{}
	var inside []int // the written names of which a member is written
	for i, t := range p.t {
		p.spend(1)
		switch {
		case t.kind == tPunct && (t.text == "]" || t.text == "}") && p.is(i+1, "="):
			p.targets(p.match[i], i, add)
		case t.kind != tIdent || !p.mayBeWritten(i) || p.is(i-1, ".") || p.is(i-1, "?."):
		case p.is(i-1, "const") || p.is(i-1, "let") || p.is(i-1, "var"): // declared here
			eq := i + 1
			if p.is(eq, ":") {
				eq = p.typeEnd(eq + 1)
			}
			if p.is(eq, "=") && p.ident(eq+1) && p.whole(eq+1) {
				aliases[t.text] = append(aliases[t.text], alias{p.t[eq+1].text, p.block(i)})
			}
		default:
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
	}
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
	for _, at := range out {
		slices.Sort(at) // a pattern's names are added after what follows them
	}
	return out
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
	for k := open + 1; k+3 < p.end(open); k++ {
		p.spend(1)
		if p.t[k].text == "this" && p.is(k+1, ".") && p.ident(k+2) && p.t[k+3].kind == tPunct && assigns[p.t[k+3].text] {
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
