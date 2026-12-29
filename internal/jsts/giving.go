package jsts

// The calls that may give a service tag its object. The Layer constructors,
// "Layer.mock", "provideService" and "Context.add" are read; any other call that could give
// one is a place that is not seen.

import (
	"path"
	"slices"
	"strings"
)

// library is the module of the "effect" library and the member of it that the
// name chain from first to last spells, "" when its root is not of the library.
func (p *parser) library(first, last int) (module, member string) {
	b := p.scopes[p.module()][p.t[first].text]
	next := first + 2 // the name after the root
	switch {
	case !effectImport(b):
		return "", ""
	case b.Name != "*" && b.Name != "default" && b.Spec == "effect":
		module = b.Name
	case b.Name != "*" && b.Name != "default": // import { succeed } from "effect/Layer"
		return path.Base(b.Spec), b.Name
	case b.Spec == "effect" && next <= last:
		module, next = p.t[next].text, next+2
	default:
		module = path.Base(b.Spec)
	}
	if next <= last {
		member = p.t[last].text
	}
	return module, member
}

// giving reads the call of the name at i when it may give a tag its object.
func (p *parser) giving(i int) {
	open := i + 1
	if p.is(open, "<") {
		if c := p.typeArgs(open); c >= 0 {
			open = c + 1
		}
	}
	if !p.is(open, "(") || reserved[p.t[i].text] || p.is(i-1, "function") {
		return
	}
	first := i
	for p.is(first-1, ".") && p.ident(first-2) {
		first -= 2
	}
	module, member := "", ""
	if !p.is(first-1, ".") {
		module, member = p.library(first, i)
	}
	switch {
	case module == "Layer" && (member == "effect" || member == "succeed" || member == "sync" || member == "scoped"):
		p.layer(open, member)
	case module != "" && strings.HasPrefix(member, "provideService") || module == "Context" && (member == "add" || member == "make"):
		// The tag and what it is given are the last two: data first or last.
		a := p.argSpans(open)
		if len(a) < 2 {
			p.unseen(a)
			return
		}
		if tag, v := a[len(a)-2], a[len(a)-1]; p.isChain(tag) {
			ctor := "succeed"
			if member == "provideServiceEffect" {
				ctor = "effect"
			}
			_, names := p.nameChain(tag.from)
			p.provide(p.name(tag.from, names), ctor, v.from, v.to)
		}
	case module == "Layer" && member == "mock":
		p.mock(open)
	case module == "Layer" || module == "Context" && (strings.HasPrefix(member, "add") || strings.HasPrefix(member, "merge")) || strings.HasPrefix(member, "provide"):
		p.unseen(p.argSpans(open))
	case module == "":
		// A function of the project may give a tag what it is handed beside it,
		// "override(Tag, impl)" or "override(Tag)(impl)". One that is handed
		// nothing that could implement the tag has nothing to give it, and
		// neither has one of this file that only yields the tag.
		a := p.argSpans(open)
		curried := p.is(p.end(open)+1, "(")
		if curried {
			p.argBuf = p.addArgs(a, p.end(open)+1)
			a = p.argBuf
		}
		// What could implement is looked for only when a tag may be named.
		if len(a) < 2 || !slices.ContainsFunc(a, p.namesTag) {
			return
		}
		impls, impl := 0, span{}
		for _, s := range a {
			if p.couldImplement(s, 0) {
				impls, impl = impls+1, s
			}
		}
		for k, tag := range a {
			// A tag is not what implements itself.
			if (impls > 1 || impls == 1 && impl != tag) && p.namesTag(tag) && (curried || first != i || !p.onlyYields(i, a[:k+1])) {
				p.unseen(a[k : k+1])
			}
		}
	}
}

// mock reads "Layer.mock(Tag, {…})", also curried. A member the object does not
// name dies when it is called, so it reaches no other definition: the layer
// replaces the named ones alone, with what is not read.
func (p *parser) mock(open int) {
	a := p.argSpans(open)
	if c := p.end(open) + 1; p.is(c, "(") {
		p.argBuf = p.addArgs(a, c)
		a = p.argBuf
	}
	if len(a) != 2 || !p.is(a[1].from, "{") || p.end(a[1].from) != a[1].to {
		p.unseen(a)
		return
	}
	var names []string
	read := true
	p.properties(a[1].from, func(_, name, _, _ int) {
		if read = read && p.ident(name); read { // not "...", "[key]" or a string
			names = append(names, strings.Clone(p.t[name].text))
		}
	})
	switch tag := a[0]; {
	case !read:
		p.unseen(a)
	case len(names) > 0 && p.namesTag(tag):
		_, path := p.nameChain(tag.from)
		p.f.Provides = append(p.f.Provides, Provide{Tag: p.name(tag.from, path), Object: -1, Replaces: names})
	}
}

// onlyYields reports that the function of this file called by the name at i
// does no more with the last of args than "yield*" it: that gets the service of
// a tag and gives the tag nothing.
func (p *parser) onlyYields(i int, args []span) bool {
	for _, a := range args {
		if p.is(a.from, "...") {
			return false
		}
	}
	d, _, ok := p.declOf(i, 0)
	if !ok {
		return false
	}
	// The "(" of its parameters.
	j := d + 1
	switch p.t[d].text {
	case "function":
		if p.is(j, "*") {
			j++
		}
		if p.rewritten(p.block(d), p.t[i].text, j) {
			return false
		}
		j++
	case "const":
		j++
		if p.is(j, ":") {
			j = p.typeEnd(j + 1)
		}
		if !p.is(j, "=") {
			return false
		}
		if j++; p.is(j, "async") {
			j++
		}
	default:
		return false
	}
	if p.is(j, "<") {
		if j = p.typeArgs(j); j < 0 {
			return false
		}
		j++
	}
	p.sortBodies()
	n, found := slices.BinarySearchFunc(p.obj.bodies, j, func(b fnBody, at int) int { return b.head - at })
	params := p.addArgs(nil, j)
	if !found || !p.is(j, "(") || len(params) < len(args) {
		return false
	}
	at := params[len(args)-1].from
	for k, q := range params {
		// A rest parameter before it moves it; a default may hand it on.
		if k < len(args) && p.is(q.from, "...") || slices.ContainsFunc(p.t[q.from:q.to+1], func(t token) bool { return t.kind == tPunct && t.text == "=" }) {
			return false
		}
	}
	if !p.ident(at) {
		return false
	}
	for k, b := p.obj.bodies[n].at, p.obj.bodies[n]; k <= b.end && k < len(p.t); k++ {
		p.spend(1)
		if p.is(k, "arguments") || p.is(k, p.t[at].text) && !p.is(k-1, ".") && !(p.is(k-1, "*") && p.is(k-2, "yield")) {
			return false
		}
	}
	return true
}

// couldImplement reports that the argument a may be what implements a tag: an
// object, a function, a class, or a name the file sets to one.
func (p *parser) couldImplement(a span, depth int) bool {
	v := a.from
	for p.is(v, "(") && v < a.to {
		v++
	}
	if p.is(v, "{") || p.is(v, "new") || p.is(v, "class") || p.fnValue(a.from, a.to) {
		return true
	}
	if depth > 2 || !p.ident(v) || reserved[p.t[v].text] || v != a.to && !p.is(v+1, "as") && !p.is(v+1, "satisfies") && !p.is(v+1, "!") {
		return false
	}
	k, in, ok := p.declOf(v, 0)
	if !ok {
		return false
	}
	switch p.t[k].text {
	case "function":
		return true
	case "class": // a tag is no implementation of another
		return !p.is(k+2, "extends") || !p.effectName(k+3, "Context") && !p.effectName(k+3, "Effect")
	case "let", "var":
		if p.rewritten(in, p.t[v].text, k+1) {
			return true
		}
	}
	j := k + 2
	if p.is(j, ":") {
		j = p.typeEnd(j + 1)
	}
	return p.is(j, "=") && p.couldImplement(span{j + 1, p.exprEnd(j + 1)}, depth+1)
}

// argSpans is the arguments of the call whose parenthesis is at open, good until
// it is asked again.
func (p *parser) argSpans(open int) []span {
	p.argBuf = p.addArgs(p.argBuf[:0], open)
	return p.argBuf
}

// addArgs adds to out the arguments of the call whose parenthesis is at open.
func (p *parser) addArgs(out []span, open int) []span {
	from, close := open+1, p.end(open)
	for k := from; k <= close; k++ {
		switch {
		case k == close || p.is(k, ","):
			if k > from {
				out = append(out, span{from, k - 1})
			}
			from = k + 1
		case p.is(k, "(") || p.is(k, "[") || p.is(k, "{"):
			k = p.end(k)
		case p.is(k, "<"):
			if c := p.typeArgs(k); c >= 0 {
				k = c
			}
		}
	}
	return out
}

// isChain reports that the argument a is a name chain, a type assertion aside.
func (p *parser) isChain(a span) bool {
	if !p.ident(a.from) || reserved[p.t[a.from].text] {
		return false
	}
	last := p.chainEnd(a.from)
	return last == a.to || p.is(last+1, "as")
}

// namesTag reports that the argument a is a chain that may name a tag.
func (p *parser) namesTag(a span) bool { return p.isChain(a) && p.mayNameTag(a.from) }

// unseen records a place for each argument that may name a tag: it may be given
// anything there.
func (p *parser) unseen(args []span) {
	for _, a := range args {
		if !p.namesTag(a) {
			continue
		}
		_, names := p.nameChain(a.from)
		p.f.Provides = append(p.f.Provides, Provide{Tag: p.name(a.from, names), Object: -1})
	}
}

// mayNameTag reports that the chain at first may name a tag of the project: it
// ends in a name with a capital and starts at one the file imports or declares.
func (p *parser) mayNameTag(first int) bool {
	name := p.t[p.chainEnd(first)].text
	if name == "" || name[0] < 'A' || name[0] > 'Z' {
		return false
	}
	b := p.scopes[p.module()][p.t[first].text]
	return b.Kind == Imported && !effectImport(b) || b.Kind == Defined
}

// layer reads the Layer constructor ctor whose parenthesis is at open.
func (p *parser) layer(open int, ctor string) {
	j, close := open+1, p.end(open)
	if !p.ident(j) {
		return
	}
	last, names := p.nameChain(j)
	v := last + 2
	switch {
	case p.is(last+1, ",") && v < close:
	case p.is(last+1, ")") && p.is(last+2, "("): // Layer.effect(Tag)(value)
		v, close = last+3, p.end(last+2)
	default:
		return
	}
	end := p.exprEnd(v)
	if end > close {
		end = close - 1
	}
	p.provide(p.name(j, names), ctor, v, end)
}
