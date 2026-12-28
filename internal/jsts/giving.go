package jsts

// The calls that may give a service tag its object. The Layer constructors,
// "provideService" and "Context.add" are read; any other call that could give
// one is a place that is not seen.

import (
	"path"
	"strings"
)

// library is the module of the "effect" library and the member of it that the
// chain root.names spells, "" when root is not of the library.
func (p *parser) library(root string, names []string) (module, member string) {
	b := p.scopes[p.module()][root]
	switch {
	case !effectImport(b):
		return "", ""
	case b.Name != "*" && b.Name != "default" && b.Spec == "effect":
		module = b.Name
	case b.Name != "*" && b.Name != "default": // import { succeed } from "effect/Layer"
		return path.Base(b.Spec), b.Name
	case b.Spec == "effect" && len(names) > 0:
		module, names = names[0], names[1:]
	default:
		module = path.Base(b.Spec)
	}
	if len(names) > 0 {
		member = names[len(names)-1]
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
		_, names := p.nameChain(first)
		module, member = p.library(p.t[first].text, names)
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
		if tag, names, ok := p.chainArg(a[len(a)-2]); ok {
			ctor, v := "succeed", a[len(a)-1]
			if member == "provideServiceEffect" {
				ctor = "effect"
			}
			p.provide(p.name(tag, names), ctor, v.from, v.to)
		}
	case module == "Layer" || module == "Context" && (strings.HasPrefix(member, "add") || strings.HasPrefix(member, "merge")) || strings.HasPrefix(member, "provide"):
		p.unseen(p.argSpans(open))
	case module == "":
		// A function of the project takes a tag to give it an object with what
		// else it takes; one that takes the tag alone has nothing to give it.
		if a := p.argSpans(open); len(a) > 1 || p.is(p.end(open)+1, "(") {
			p.unseen(a)
		}
	}
}

// argSpans is the arguments of the call whose parenthesis is at open.
func (p *parser) argSpans(open int) (out []span) {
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

// chainArg is the name chain that the argument a is, a type assertion aside.
func (p *parser) chainArg(a span) (first int, names []string, ok bool) {
	if !p.ident(a.from) || reserved[p.t[a.from].text] {
		return 0, nil, false
	}
	last, names := p.nameChain(a.from)
	return a.from, names, last == a.to || p.is(last+1, "as")
}

// unseen records a place for each argument that may name a tag: it may be given
// anything there.
func (p *parser) unseen(args []span) {
	for _, a := range args {
		first, names, ok := p.chainArg(a)
		if !ok || !p.mayNameTag(p.t[first].text, names) {
			continue
		}
		p.f.Provides = append(p.f.Provides, Provide{Tag: p.name(first, names), Object: -1})
	}
}

// mayNameTag reports that root.names may be a tag of the project: a name with a
// capital, imported or declared by the file.
func (p *parser) mayNameTag(root string, names []string) bool {
	name := root
	if n := len(names); n > 0 {
		name = names[n-1]
	}
	if name == "" || name[0] < 'A' || name[0] > 'Z' {
		return false
	}
	b := p.scopes[p.module()][root]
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
