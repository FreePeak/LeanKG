package jsts

// A type runs no code, so the use pass skips its tokens. What a type takes from
// elsewhere is read here, and the declarations that are no definition are made
// here: "who uses T" has no answer without both.

import (
	"cmp"
	"slices"
	"strings"
)

// typeKey is the name a scope holds a type declaration under: a type and a value
// of one name are two things.
func typeKey(name string) string { return "\x00" + name }

// typeUse is one name a type takes from elsewhere.
type typeUse struct {
	at, root int    // tokens of the name and of the first name of "a.b.T" (at without a dot)
	spec     string // import("spec").T
	value    bool   // "typeof x" and a computed key name a value
}

// heritage is one entry of "implements", or of what an interface extends.
type heritage struct {
	class string // the class; "" for a symbol
	sym   int    // index into File.Symbols, without class
	at    int    // token of the name
	name  string // "T" or "ns.T"
}

// symbolSpan is the tokens of one declaration of File.Symbols[sym] and the scope
// that declares it.
type symbolSpan struct {
	in, scope span
	sym       int
}

// The names that are no type of anyone.
var (
	keywordType = words("any bigint boolean const false intrinsic never null number object readonly string symbol this true undefined unique unknown void")
	// builtinType are the types of the language's library: unbound, they are
	// those and no name of the project.
	builtinType = words("Array AsyncIterable Awaited Boolean Capitalize ConstructorParameters Date Error Exclude Extract Function InstanceType Iterable Iterator Lowercase Map NonNullable Number Object Omit Parameters Partial Pick Promise PromiseLike ReadonlyArray Readonly Record RegExp Required ReturnType Set String Symbol Uncapitalize Uppercase WeakMap WeakSet")
)

// passesOn are the language's types that may give the members of a type
// argument.
var passesOn = words("Awaited Exclude Extract NonNullable Omit Partial Pick Readonly Required")

// PassesOn reports that what the language's own name<T> stands for may be T.
// Other generics are not asked: most take T and have none of its members.
func PassesOn(name string) bool { return passesOn[name] }

// typeAt reads the type that starts at i and returns the token after it.
func (p *parser) typeAt(i int) int {
	if p.is(i, "|") || p.is(i, "&") {
		i++
	}
	i = p.typeOperand(i)
	for {
		switch {
		case p.is(i, "|"), p.is(i, "&"):
			i = p.typeOperand(i + 1)
		case p.is(i, "extends") && !p.is(i+1, ":") && !p.is(i+1, "?"):
			held := len(p.infers)
			i = p.typeAt(i + 1)
			if p.is(i, "?") {
				from := i
				i = p.typeAt(i + 1)
				// What "infer" names holds in the true branch alone.
				for _, name := range p.infers[held:] {
					p.add(span{from, i - 1}, typeKey(name), Binding{Kind: Local})
				}
				p.infers = p.infers[:held]
				if p.is(i, ":") {
					i = p.typeAt(i + 1)
				}
			}
			p.infers = p.infers[:held]
			return i
		case p.is(i, "is") && !p.t[i].nl: // "this is T"
			i = p.typeAt(i + 1)
		default:
			return i
		}
	}
}

// typeSuffix passes "[]" and "[K]" after a type.
func (p *parser) typeSuffix(i int) int {
	for p.is(i, "[") && !p.t[i].nl {
		if !p.is(i+1, "]") {
			p.typeAt(i + 1)
		}
		i = p.end(i) + 1
	}
	return i
}

// startsType reports that a type may start at i, so the word before it is an
// operator and no name.
func (p *parser) startsType(i int) bool {
	return i < len(p.t) && (p.t[i].kind != tPunct || p.is(i, "(") || p.is(i, "{") || p.is(i, "[") || p.is(i, "<"))
}

func (p *parser) typeOperand(i int) int {
	p.spend(1)
	if i < 0 || i >= len(p.t) {
		return i
	}
	switch t := p.t[i]; {
	case p.template(i): // each ${} of a template type follows it in parentheses
		j := i + 1
		for p.is(j, "(") {
			p.typeAt(j + 1)
			j = p.end(j) + 1
		}
		return p.typeSuffix(j)
	case t.kind == tString || t.kind == tNumber:
		return p.typeSuffix(i + 1)
	case p.is(i, "("):
		c := p.end(i)
		if p.is(c+1, "=>") {
			p.typeSignature(i)
			return p.typeAt(c + 2)
		}
		p.typeAt(i + 1)
		return p.typeSuffix(c + 1)
	case p.is(i, "<"): // a generic function type
		c := p.typeArgs(i)
		if c < 0 {
			return i + 1
		}
		p.typeParams(i, c, span{i, max(c, p.typeEnd(c+1)-1)})
		return p.typeOperand(c + 1)
	case p.is(i, "{"):
		p.typeMembers(i)
		return p.typeSuffix(p.end(i) + 1)
	case p.is(i, "["):
		p.typeTuple(i)
		return p.typeSuffix(p.end(i) + 1)
	case p.is(i, "-"):
		return p.typeSuffix(i + 2)
	case t.kind != tIdent:
		return i
	case (p.is(i, "keyof") || p.is(i, "readonly") || p.is(i, "unique") || p.is(i, "abstract") || p.is(i, "new")) && p.startsType(i+1):
		return p.typeOperand(i + 1)
	case p.is(i, "asserts") && p.ident(i+1) && !p.t[i+1].nl:
		if p.is(i+2, "is") {
			return p.typeAt(i + 3)
		}
		return i + 2
	case p.is(i, "infer") && p.ident(i+1):
		p.infers = append(p.infers, p.t[i+1].text)
		if p.is(i+2, "extends") { // its constraint, no conditional of its own
			return p.typeOperand(i + 3)
		}
		return p.typeSuffix(i + 2)
	case p.is(i, "typeof"):
		return p.typeSuffix(p.typeOf(i + 1))
	case p.is(i, "import") && p.is(i+1, "("):
		return p.typeSuffix(p.importType(i, false))
	}
	return p.typeSuffix(p.typeRef(i))
}

// typeRef reads "a.b.T<…>" at i.
func (p *parser) typeRef(i int) int {
	last := p.chainEnd(i)
	j := last + 1
	if last == i && p.is(j, "is") && !p.t[j].nl { // "x is T" names a parameter
		return p.typeAt(j + 1)
	}
	if !keywordType[p.t[i].text] {
		p.noteType(i, last, false)
	}
	return p.typeArgsAt(j)
}

// noteType records every name of the chain from i to last: "a.b.T" uses a, a.b
// and a.b.T.
func (p *parser) noteType(i, last int, value bool) {
	for at := i; at <= last; at += 2 {
		p.typeUses = append(p.typeUses, typeUse{at: at, root: i, value: value})
	}
}

// chain is the names from token from to token to, "" when there is none.
func (p *parser) dotted(from, to int) string {
	var names []string
	for at := from; at <= to; at += 2 {
		names = append(names, p.t[at].text)
	}
	return strings.Join(names, ".")
}

func (p *parser) typeArgsAt(i int) int {
	if p.is(i, "<") && !p.t[i].nl {
		if c := p.typeArgs(i); c >= 0 {
			p.typeList(i+1, c)
			return c + 1
		}
	}
	return i
}

// generics is the ">" of the list that opens at i, -1 when none does.
func (p *parser) generics(i int) int {
	if !p.is(i, "<") {
		return -1
	}
	return p.typeArgs(i)
}

// typeOf reads what follows "typeof": a value.
func (p *parser) typeOf(i int) int {
	if p.is(i, "import") && p.is(i+1, "(") {
		return p.importType(i, true)
	}
	if !p.ident(i) {
		return i
	}
	last := p.chainEnd(i)
	if !p.is(i, "this") {
		p.noteType(i, last, true)
	}
	return p.typeArgsAt(last + 1)
}

// importType reads `import("spec").a.T` at i, after "typeof" a value.
func (p *parser) importType(i int, value bool) int {
	j := p.end(i+1) + 1
	if i+2 >= len(p.t) || p.t[i+2].kind != tString || !p.is(j, ".") || !p.ident(j+1) {
		return j
	}
	last := p.chainEnd(j + 1)
	for at := j + 1; at <= last; at += 2 {
		p.typeUses = append(p.typeUses, typeUse{at: at, root: j + 1, spec: p.t[i+2].text, value: value})
	}
	return p.typeArgsAt(last + 1)
}

// typeList reads the types between the tokens from and to, split by commas.
func (p *parser) typeList(from, to int) {
	for i := from; i < to; {
		i = max(p.typeAt(i), i+1)
		if p.is(i, ",") {
			i++
		}
	}
}

// past is the token after the comma that ends what is being read at i, or to.
func (p *parser) past(i, to int) int {
	for ; i < to && !p.is(i, ","); i++ {
		if p.is(i, "(") || p.is(i, "[") || p.is(i, "{") {
			i = p.end(i)
		}
	}
	return i + 1
}

func (p *parser) typeTuple(open int) {
	end := p.end(open)
	for i := open + 1; i < end; {
		if p.is(i, "...") {
			i++
		}
		switch { // a named element
		case p.ident(i) && p.is(i+1, ":"):
			i += 2
		case p.ident(i) && p.is(i+1, "?") && p.is(i+2, ":"):
			i += 3
		}
		i = p.past(max(p.typeAt(i), i+1), end)
	}
}

// typeMembers reads the object type whose "{" is at open.
func (p *parser) typeMembers(open int) {
	braces := span{open, p.end(open)}
	for i := open + 1; i < braces.to; {
		i = max(p.typeMember(i, braces), i+1)
		for p.is(i, ";") || p.is(i, ",") {
			i++
		}
	}
}

func (p *parser) typeMember(i int, braces span) int {
	for p.ident(i) && modifiers[p.t[i].text] && (p.ident(i+1) || p.is(i+1, "[")) {
		i++
	}
	if p.is(i, "+") || p.is(i, "-") {
		i++
	}
	switch {
	case p.is(i, "["):
		switch {
		case p.ident(i+1) && p.is(i+2, "in"): // a mapped type
			p.add(braces, typeKey(p.t[i+1].text), Binding{Kind: Local})
			if n := p.typeAt(i + 3); p.is(n, "as") {
				p.typeAt(n + 1)
			}
		case p.ident(i+1) && p.is(i+2, ":"): // an index signature
			p.typeAt(i + 3)
		case p.ident(i + 1): // a computed key
			p.noteType(i+1, p.chainEnd(i+1), true)
		}
		i = p.end(i) + 1
	case p.is(i, "(") || p.is(i, "<"): // a call signature
	case p.is(i, "new") && (p.is(i+1, "(") || p.is(i+1, "<")):
		i++
	default: // the name
		i++
	}
	for p.is(i, "?") || p.is(i, "!") || p.is(i, "+") || p.is(i, "-") {
		i++
	}
	if p.is(i, "<") {
		if c := p.typeArgs(i); c >= 0 {
			end := c
			if p.is(c+1, "(") {
				end = p.end(c + 1)
				if p.is(end+1, ":") {
					end = p.typeEnd(end+2) - 1
				}
			}
			p.typeParams(i, c, span{i, max(c, end)})
			i = c + 1
		}
	}
	if p.is(i, "(") {
		p.typeSignature(i)
		i = p.end(i) + 1
	}
	if p.is(i, ":") {
		i = p.typeAt(i + 1)
	}
	return i
}

// typeSignature reads the types of the parameters of a signature.
func (p *parser) typeSignature(open int) {
	end := p.end(open)
	for i := open + 1; i < end; {
		for p.is(i, "...") || p.ident(i) && modifiers[p.t[i].text] && p.ident(i+1) {
			i++
		}
		if p.is(i, "{") || p.is(i, "[") {
			i = p.end(i) + 1
		} else {
			i++
		}
		if p.is(i, "?") {
			i++
		}
		if p.is(i, ":") {
			i = p.typeAt(i + 1)
		}
		i = p.past(i, end)
	}
}

// typeParams binds the type parameters between "<" at lt and ">" at gt over s,
// and reads their bounds and defaults.
func (p *parser) typeParams(lt, gt int, s span) {
	if !p.typed {
		return
	}
	for i := lt + 1; i < gt; {
		for (p.is(i, "const") || p.is(i, "in") || p.is(i, "out")) && p.ident(i+1) {
			i++
		}
		if p.ident(i) {
			p.add(s, typeKey(p.t[i].text), Binding{Kind: Local})
			i++
		}
		if p.is(i, "extends") {
			i = p.typeAt(i + 1)
		}
		if p.is(i, "=") {
			i = p.typeAt(i + 1)
		}
		i = p.past(i, gt)
	}
}

// bases reads the list of names that starts at i: what class, or the interface
// or alias sym, says it is one of. It returns the token after the list.
func (p *parser) bases(i int, class string, sym int) int {
	for {
		at := i
		i = p.typeOperand(i)
		p.base(at, class, sym)
		if !p.is(i, ",") {
			return i
		}
		i++
	}
}

// base records the name chain at i as a base.
func (p *parser) base(i int, class string, sym int) {
	if !p.ident(i) || keywordType[p.t[i].text] || class == "" && sym < 0 {
		return
	}
	name := p.t[i].text
	for k := i; k < p.chainEnd(i); k += 2 {
		name += "." + p.t[k+2].text
	}
	p.heritages = append(p.heritages, heritage{class, sym, i, strings.Clone(name)})
}

// intersected records the named members of the alias sym that is written from i
// to end as an intersection: it is one of each of them.
func (p *parser) intersected(i, end, sym int) {
	if p.is(i, "&") {
		i++
	}
	var named []int
	for {
		at := i
		i = p.typeOperand(i)
		// "B[]" and B["x"] are not one of B: the member is the name alone, with
		// its type arguments.
		last := p.chainEnd(at) + 1
		if p.is(last, "<") {
			if c := p.typeArgs(last); c >= 0 {
				last = c + 1
			}
		}
		if p.ident(at) && last == i && !p.is(at, "typeof") && !p.is(at, "keyof") {
			named = append(named, at)
		}
		if !p.is(i, "&") || i <= at {
			break
		}
		i++
	}
	if i <= end { // a union or a condition: none of them for certain
		return
	}
	for _, at := range named {
		p.base(at, "", sym)
	}
}

// symbolScope reports that what is declared at i is one of the module or of a
// namespace, so that a symbol holds it.
func (p *parser) symbolScope(i int) bool {
	s := p.block(i)
	return s == p.module() || p.namespaces[s.from]
}

// symbol adds a declaration that is no definition, -1 past the bound: the file
// then keeps the rest, functions and all, and says that some are left out.
func (p *parser) symbol(kind, name string, from, to int) int {
	if len(p.f.Symbols) >= maxDefs {
		p.f.LeftOut = true
		return -1
	}
	p.f.Symbols = append(p.f.Symbols, Symbol{Kind: kind, Name: name, Start: p.line(from), End: p.line(to)})
	return len(p.f.Symbols) - 1
}

// declareType makes the type that the keyword at i declares, up to end: the
// symbol of its name, or a new one. -1 for a local one, which only hides the
// name.
func (p *parser) declareType(i int, name string, end int) int {
	s := p.block(i)
	if !p.symbolScope(i) {
		p.add(s, typeKey(name), Binding{Kind: Local})
		return -1
	}
	from := p.stmtStart(i)
	b, ok := p.scopes[s][typeKey(name)]
	if !ok || b.Kind != Declared {
		k := p.symbol("type", name, from, end)
		if k < 0 {
			p.add(s, typeKey(name), Binding{Kind: Local})
			return -1
		}
		b = Binding{Kind: Declared, Def: k}
		p.add(s, typeKey(name), b)
	}
	p.symbolSpans = append(p.symbolSpans, symbolSpan{span{from, end}, s, b.Def})
	return b.Def
}

// symbolAt is the symbol whose declaration holds the token at, -1 without one.
func (p *parser) symbolAt(at int) int {
	k, ok := slices.BinarySearchFunc(p.symbolSpans, at, func(s symbolSpan, at int) int { return s.in.from - at })
	if !ok {
		k--
	}
	if k < 0 || p.symbolSpans[k].in.to < at {
		return -1
	}
	// The names that one pattern declares share its span: the first holds it.
	for k > 0 && p.symbolSpans[k-1].in == p.symbolSpans[k].in {
		k--
	}
	return p.symbolSpans[k].sym
}

// holder is what a use at token at belongs to, as Ref.Def says it.
func (p *parser) holder(at int) int {
	if d := p.enclosing(at); d >= 0 {
		return d
	}
	if k := p.symbolAt(at); k >= 0 {
		return -2 - k
	}
	return -1
}

// interfaceDecl reads "interface N<…> extends A, B {…}" at i.
func (p *parser) interfaceDecl(i int) {
	open := p.bodyOpen(i + 2)
	if open >= len(p.t) {
		return
	}
	sym := p.declareType(i, p.t[i+1].text, p.end(open))
	p.heading(i+1, open, sym)
	p.typeMembers(open)
}

// bodyOpen is the "{" of the declaration whose head goes on at i.
func (p *parser) bodyOpen(i int) int {
	for i < len(p.t) && !p.is(i, "{") {
		if p.is(i, "<") {
			i = max(i, p.typeArgs(i))
		}
		i++
	}
	return i
}

// heading reads what follows the name at i up to the "{" at open: type
// parameters, which hold to the closing brace, and the lists of "extends" and
// "implements", which go to the symbol sym.
func (p *parser) heading(i, open, sym int) {
	j := i + 1
	if c := p.generics(j); c >= 0 {
		p.typeParams(j, c, span{i, p.end(open)})
		j = c + 1
	}
	for j < open && (p.is(j, "extends") || p.is(j, "implements")) {
		j = p.bases(j+1, "", sym)
	}
}

// aliasDecl reads "type N<…> = T" at i, the "=" at eq.
func (p *parser) aliasDecl(i, eq int) {
	end := max(eq, p.typeEnd(eq+1)-1)
	sym := p.declareType(i, p.t[i+1].text, end)
	if c := p.generics(i + 2); c >= 0 {
		p.typeParams(i+2, c, span{i + 1, end})
	}
	p.skipType(eq + 1)
	if sym >= 0 {
		p.intersected(eq+1, end, sym)
	}
}

// vagueType declares name as a type that cannot be followed, a namespace or an
// alias of one: a use of it is open, and no use of an ambient type.
func (p *parser) vagueType(s span, name string) {
	if _, ok := p.scopes[s][typeKey(name)]; !ok {
		p.add(s, typeKey(name), Binding{Kind: Unbound, Name: "."})
	}
}

// enumDecl makes the enum at i, whose body ends at end: a value and a type.
func (p *parser) enumDecl(i, end int) {
	name, s := p.t[i+1].text, p.block(i)
	k := p.declareType(i, name, end)
	b := Binding{Kind: Local}
	if k >= 0 {
		b = Binding{Kind: Declared, Def: k}
	}
	p.add(s, name, b)
}

// ambient reads the types of a block that only declares.
func (p *parser) ambient(from, to int) {
	for i := from; i < to; i++ {
		next := i
		switch {
		case p.is(i, ":"), p.is(i, "extends"), p.is(i, "implements"):
			next = p.typeAt(i+1) - 1
		case p.is(i, "type") && p.ident(i+1):
			j := i + 2
			if c := p.generics(j); c >= 0 {
				p.typeParams(j, c, span{i + 1, max(c, p.typeEnd(c+2)-1)})
				j = c + 1
			}
			if p.is(j, "=") {
				next = p.typeAt(j+1) - 1
			}
		case (p.is(i, "interface") || p.is(i, "class")) && p.ident(i+1):
			if open := p.bodyOpen(i + 2); open < to {
				p.heading(i+1, open, -1)
				p.typeMembers(open)
				next = p.end(open)
			}
		case p.is(i, "function") && p.ident(i+1): // signed like a member
			next = p.typeMember(i+1, span{from, to}) - 1
		}
		i = max(i, next)
	}
}

// noteTypes records the uses that the types of the file hold, once every
// definition is known.
func (p *parser) noteTypes() {
	slices.SortFunc(p.typeUses, func(a, b typeUse) int { return cmp.Or(a.at-b.at, a.root-b.root) })
	p.typeUses = slices.CompactFunc(p.typeUses, func(a, b typeUse) bool { return a.at == b.at && a.root == b.root })
	for _, u := range p.typeUses {
		r := Ref{Line: p.line(u.at), Name: p.t[u.at].text, Type: !u.value, Static: true}
		recv := ""
		switch {
		case u.spec != "":
			r.RecvKind, r.Bind, r.Via = Named, Binding{Kind: Imported, Spec: u.spec, Name: "*"}, p.dotted(u.root, u.at-2)
		case u.root != u.at:
			r.RecvKind, recv, r.Via = Named, p.t[u.root].text, p.dotted(u.root+2, u.at-2)
		case r.Type && builtinType[r.Name] && p.lookupType(u.at, r.Name).Kind == Unbound:
			continue
		}
		// The types must not cost a file its functions: past the bound the
		// rest of them is not read.
		if len(p.f.Refs) >= maxRefs {
			p.f.Incomplete = true
			break
		}
		r.Def = p.holder(u.at)
		p.pend = append(p.pend, pending{at: u.at, ref: len(p.f.Refs), name: r.Name, recvName: recv})
		p.f.Refs = append(p.f.Refs, r)
	}
}

// lookupType is what name is at token at, where a type is expected.
func (p *parser) lookupType(at int, name string) Binding {
	key := typeKey(name)
	for k := p.nest.at[at]; k >= 0; k = p.nest.parent[k] {
		p.spend(1)
		s := p.scopes[p.nest.spans[k]]
		v, ok := s[name]
		if ok && v.Kind == Defined && p.f.Defs[v.Def].Kind == "class" {
			return v
		}
		if t, ok := s[key]; ok {
			return t
		}
		if ok && (v.Kind == Imported || v.Kind == Declared) {
			return v
		}
	}
	return Binding{}
}

// bindBases gives each class, interface and alias what it says it is one of.
func (p *parser) bindBases() {
	for _, h := range p.heritages {
		name, member, dotted := strings.Cut(h.name, ".")
		b := p.lookupType(h.at, name)
		if dotted {
			// Only a namespace import says which module has the member.
			if b.Kind == Imported && b.Name == "*" {
				b.Name = member
			} else {
				b = Binding{Kind: Loose, Name: member}
			}
		}
		if h.class == "" {
			p.f.Symbols[h.sym].Bases = append(p.f.Symbols[h.sym].Bases, b)
			continue
		}
		p.implements(h.class, b)
	}
}

func (p *parser) implements(class string, bases ...Binding) {
	if p.f.Implements == nil {
		p.f.Implements = map[string][]Binding{}
	}
	p.f.Implements[class] = append(p.f.Implements[class], bases...)
}

// settle drops the symbols that hold nothing of their own, once every use is
// bound: an interface that a class of its name takes, and a constant that
// nothing exports and no other definition or symbol uses.
func (p *parser) settle() {
	if len(p.f.Symbols) == 0 {
		return
	}
	used := make([]bool, len(p.f.Symbols))
	use := func(b Binding, in int) {
		if (b.Kind == Local || b.Kind == Loose) && b.Def > 0 {
			if k := int(p.f.Values[b.Def-1].Sym) - 1; k >= 0 && in != -1 && in != -2-k {
				used[k] = true
			}
		}
	}
	for _, r := range p.f.Refs {
		use(r.Bind, r.Def)
	}
	for _, b := range p.f.Exports {
		use(b, 0)
	}
	// into is, by dropped symbol, the definition that takes its uses.
	into := map[int]int{}
	for _, s := range p.symbolSpans {
		sym := &p.f.Symbols[s.sym]
		if v, ok := p.scopes[s.scope][sym.Name]; ok && sym.Kind == "type" && v.Kind == Defined && p.f.Defs[v.Def].Kind == "class" {
			p.implements(sym.Name, sym.Bases...)
			sym.Kind, sym.Bases, into[s.sym] = "", nil, v.Def
		}
	}
	for k := range p.f.Symbols {
		if s := &p.f.Symbols[k]; s.Kind == "constant" && !used[k] {
			s.Kind = ""
		}
	}
	for i := range p.f.Values {
		if v := &p.f.Values[i]; v.Sym > 0 && p.f.Symbols[v.Sym-1].Kind == "" {
			v.Sym = 0
		}
	}
	// A dropped name of a pattern leaves its uses to a kept one.
	held := map[span]int{}
	for _, s := range p.symbolSpans {
		if _, ok := held[s.in]; !ok && p.f.Symbols[s.sym].Kind != "" {
			held[s.in] = s.sym
		}
	}
	for _, s := range p.symbolSpans {
		if k, ok := held[s.in]; ok && p.f.Symbols[s.sym].Kind == "" {
			into[s.sym] = -2 - k
		}
	}
	for i := range p.f.Refs {
		if r := &p.f.Refs[i]; r.Def <= -2 && p.f.Symbols[-2-r.Def].Kind == "" {
			if d, ok := into[-2-r.Def]; ok {
				r.Def = d
			} else {
				r.Def = -1
			}
		}
	}
}
