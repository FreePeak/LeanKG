package jsts

// The objects that a function returns or a service tag is given: what a
// variable set from the function or the tag holds. Recorded as written; the
// resolver proves the names (internal/index/tsservice.go).

import (
	"slices"
	"strings"
)

// Expr is "root.a.b", called, awaited or behind "yield*".
type Expr struct {
	Root                     Binding
	Path                     []string
	Called, Awaited, Yielded bool
	// Written is the members that the file gives another value in the variable
	// set from this: they are not what the value holds.
	Written []string
}

// Mode is how the object of a function is had.
type Mode uint8

const (
	ModeCall      Mode = iota // f()
	ModeAwait                 // await f()
	ModeYieldCall             // yield* f()
	ModeYield                 // yield* f
)

// Member is a property that is certainly a function, or may be one.
type Member struct {
	Name  string
	Def   int // the definition written in the object, -1 for another name of one
	Alias int // 1-based into File.Exprs
}

// Object is what an object literal, or every one a function returns, holds:
// only the members that all of them name alike.
type Object struct {
	Mode    Mode
	Members []Member
	Of      []int // 1-based into File.Exprs: the "X.of" around it, each a tag
}

// Provide is one place that gives a service tag its object.
type Provide struct {
	Tag    int // 1-based into File.Exprs
	Object int // index into File.Objects, -1
	Value  int // 1-based into File.Exprs: the name the object comes from, 0
	// Replaces is the members of a "Layer.mock": it gives them alone, with what
	// is not read.
	Replaces []string
}

type fnBody struct {
	head, at, end int // the parameters, the first token of the body and its last
}

// exprAt is where the Root of an Expr is looked up.
type exprAt struct {
	at   int
	name string
}

type objects struct {
	bodies []fnBody
	starts map[int]int // first token of a body -> index into bodies
	roots  []exprAt    // by File.Exprs
	found  map[int]found
	defAt  map[int]int       // first token of a definition -> index
	fields map[[2]string]int // class, field -> 1-based Expr, -1: several
	inits  map[[2]string]int // class, field -> first token of its value
	order  []fieldInit       // of inits, as written
	tags   []int             // definitions that are service tags
	// decls is the keyword that declares each name by its scope, built when a
	// name is first looked up.
	decls  map[declared]int
	around nesting // of bodies, built when an "X.of" asks
	// written is, by the "{" of a constant's object, the members of it that the
	// file gives another value.
	written map[int][]string
}

type declared struct {
	in   span
	name string
}

type fieldInit struct {
	key [2]string
	at  int
}

// found is an object literal read once: its members, and whether it may hold
// more than them.
type found struct{ members []Member }

func (p *parser) fnBodyAt(head, at int) {
	b := fnBody{head, at, 0}
	if p.is(at, "{") {
		b.end = p.end(at)
		p.funcBodies[at] = true
	} else {
		b.end = p.exprEnd(at)
	}
	p.obj.bodies = append(p.obj.bodies, b)
}

// effectName reports that the name at i is one of the "effect" library.
func (p *parser) effectName(i int, names ...string) bool {
	if !p.ident(i) || p.is(i-1, ".") || !slices.Contains(names, p.t[i].text) {
		return false
	}
	return effectImport(p.scopes[p.module()][p.t[i].text])
}

func effectImport(b Binding) bool {
	return b.Kind == Imported && (b.Spec == "effect" || strings.HasPrefix(b.Spec, "effect/"))
}

// chainEnd is the token of the last name of the name chain at i.
func (p *parser) chainEnd(i int) int {
	for p.is(i+1, ".") && p.ident(i+2) {
		i += 2
	}
	return i
}

// nameChain is the name chain at i: the token of its last name and the names
// after the first.
func (p *parser) nameChain(i int) (last int, path []string) {
	last = p.chainEnd(i)
	if last > i {
		path = make([]string, 0, (last-i)/2)
	}
	for k := i + 2; k <= last; k += 2 {
		path = append(path, p.t[k].text)
	}
	return last, path
}

func (p *parser) addExpr(at int, e Expr) int {
	p.f.Exprs = append(p.f.Exprs, e)
	p.obj.roots = append(p.obj.roots, exprAt{at, p.t[at].text})
	return len(p.f.Exprs)
}

// expr records the value from i to end when it is a name chain, called or not,
// and returns it 1-based, else 0.
func (p *parser) expr(i, end int) int {
	var e Expr
	switch {
	case p.is(i, "await"):
		e.Awaited, i = true, i+1
	case p.is(i, "yield") && p.is(i+1, "*"):
		e.Yielded, i = true, i+2
	}
	if !p.ident(i) || reserved[p.t[i].text] {
		return 0
	}
	last := p.chainEnd(i)
	single := last == i
	j := last + 1
	if p.is(j, "<") {
		if c := p.typeArgs(j); c >= 0 {
			j = c + 1
		}
	}
	if p.is(j, "(") {
		e.Called, last = true, p.end(j)
	}
	if last != end || !e.Called && !e.Yielded && single {
		return 0
	}
	_, e.Path = p.nameChain(i)
	return p.addExpr(i, e)
}

// madeBy is expr for what a variable or a field is set to: only a call or a
// "yield*" gives it the members of an object.
func (p *parser) madeBy(i, end int) int {
	if !p.is(i, "yield") && !p.is(end, ")") {
		return 0
	}
	return p.expr(i, end)
}

// name records the chain at i itself, as an alias or a tag.
func (p *parser) name(i int, path []string) int { return p.addExpr(i, Expr{Path: path}) }

// sortBodies puts the bodies in the order of their heads and indexes them by
// their first token, once, when a body is first looked for.
func (p *parser) sortBodies() {
	if p.obj.starts != nil {
		return
	}
	slices.SortStableFunc(p.obj.bodies, func(a, b fnBody) int { return a.head - b.head })
	p.obj.starts = make(map[int]int, len(p.obj.bodies))
	for i, b := range p.obj.bodies {
		p.obj.starts[b.at] = i
	}
}

// mainBody is the largest function body between from and to.
func (p *parser) mainBody(from, to int) (fnBody, bool) {
	var best fnBody
	ok := false
	p.sortBodies()
	for k, _ := slices.BinarySearchFunc(p.obj.bodies, from, func(b fnBody, at int) int { return b.head - at }); k < len(p.obj.bodies); k++ {
		b := p.obj.bodies[k]
		p.spend(1)
		if b.head > to {
			break
		}
		if b.end <= to && (!ok || b.end-b.at > best.end-best.at) {
			best, ok = b, true
		}
	}
	return best, ok
}

// mode is how the value of the function b is had.
func (p *parser) mode(b fnBody) Mode {
	k := b.head - 1
	if p.ident(k) && !p.is(k, "function") && !p.is(k, "async") {
		k--
	}
	gen := p.is(k, "*")
	if gen {
		k--
	}
	if p.is(k, "function") {
		k--
	}
	async := p.is(k, "async")
	if async {
		k--
	}
	switch {
	case gen && p.is(k, "(") && p.is(k-1, "gen") && p.effectName(k-3, "Effect"):
		return ModeYield
	case gen:
		return ModeYieldCall
	case async:
		return ModeAwait
	}
	return ModeCall
}

// returned adds to out the value of each return of the body b itself.
func (p *parser) returned(b fnBody, out []int) []int {
	if !p.is(b.at, "{") {
		return append(out, b.at)
	}
	p.sortBodies()
	for k := b.at + 1; k < b.end; k++ {
		p.spend(1)
		// A body is a block or follows "=>": only there is one looked up.
		if p.t[k].text == "{" || p.t[k-1].text == "=>" {
			if i, ok := p.obj.starts[k]; ok {
				k = max(k, p.obj.bodies[i].end)
				continue
			}
		}
		if !p.is(k, "return") || p.is(k-1, ".") || p.is(k+1, ":") {
			continue
		}
		v := k + 1
		// Nothing, or a failure that is raised: no value comes back.
		if p.t[v].nl || p.is(v, ";") || p.is(v, "}") || p.is(v, "undefined") || p.is(v, "null") ||
			p.is(v, "yield") && p.is(v+1, "*") && (p.is(v+2, "new") ||
				p.effectName(v+2, "Effect") && (p.is(v+4, "fail") || p.is(v+4, "die") || p.is(v+4, "interrupt"))) {
			continue
		}
		out = append(out, v)
	}
	return out
}

// whole reports that the value ending at last is all of its expression, a type
// assertion aside: it is neither side of "x ?? y" nor the test of "c ? x : y".
func (p *parser) whole(last int) bool {
	e := last + 1
	for p.is(e, "as") || p.is(e, "satisfies") {
		e = p.typeEnd(e + 1)
	}
	return e >= len(p.t) || p.is(e, ";") || p.is(e, "}") || p.is(e, ")") || p.is(e, ",") ||
		p.t[e].nl && p.ident(e) && !p.is(e, "in") && !p.is(e, "instanceof")
}

// literal is the "{" of the object that the value at v is: written there, given
// to "X.of", or held by a constant of the body b. of is the "X.of" chains.
func (p *parser) literal(v int, b fnBody, of []int, depth int) (int, []int, bool) {
	if p.is(v, "(") && p.is(v+1, "{") {
		if !p.whole(p.end(v)) || p.is(p.end(v+1)+1, ",") {
			return 0, nil, false
		}
		v++
	}
	if p.is(v, "{") {
		return v, of, p.whole(p.end(v))
	}
	if !p.ident(v) || depth > 2 {
		return 0, nil, false
	}
	if p.ofCall(v) {
		last, path := p.nameChain(v)
		if !p.whole(p.end(last + 1)) {
			return 0, nil, false
		}
		return p.literal(last+2, b, append(of, p.name(v, path[:len(path)-1])), depth+1)
	}
	if p.chainEnd(v) != v || !p.whole(v) {
		return 0, nil, false
	}
	k, ok := p.constOf(v, b)
	if !ok {
		return 0, nil, false
	}
	all, written := p.writtenOf(p.block(k), p.t[v].text, k+1)
	j := k + 2
	if p.is(j, ":") {
		j = p.typeEnd(j + 1)
	}
	if all || !p.is(j, "=") {
		return 0, nil, false
	}
	open, of, ok := p.literal(j+1, b, of, depth+1)
	if ok && written != nil {
		if p.obj.written == nil {
			p.obj.written = map[int][]string{}
		}
		p.obj.written[open] = append(p.obj.written[open], written...)
	}
	return open, of, ok
}

// unwritten is members without those of the object at open that the file gives
// another value.
func (p *parser) unwritten(open int, members []Member) []Member {
	names := p.obj.written[open]
	if names == nil {
		return members
	}
	return slices.DeleteFunc(slices.Clone(members), func(m Member) bool { return slices.Contains(names, m.Name) })
}

// constOf is the "const" token that declares the name at v, as seen there: ok
// when the declaration v sees is a constant written in the body b.
func (p *parser) constOf(v int, b fnBody) (int, bool) {
	k, _, ok := p.declOf(v, b.at)
	return k, ok && p.t[k].text == "const"
}

// declOf is the keyword that declares the name at v, as seen there, and the
// scope of the declaration, which starts at from or later; not ok for a
// parameter or an import.
func (p *parser) declOf(v, from int) (int, span, bool) {
	p.nestScopes(p.inScope)
	name := p.t[v].text
	for k := p.nest.at[v]; k >= 0; k = p.nest.parent[k] {
		p.spend(1)
		in := p.nest.spans[k]
		if _, ok := p.scopes[in][name]; ok {
			if in.from < from {
				break
			}
			at, ok := p.declarations()[declared{in, name}]
			return at, in, ok
		}
	}
	return 0, span{}, false
}

// declarations is the keyword that declares each name by its scope.
func (p *parser) declarations() map[declared]int {
	if p.obj.decls == nil {
		p.obj.decls = make(map[declared]int, len(p.marks.decls))
		for _, i := range p.marks.decls {
			name := i + 1
			if p.t[i].text == "function" && p.is(name, "*") {
				name++
			}
			if p.ident(name) {
				p.obj.decls[declared{p.block(i), p.t[name].text}] = i
			}
		}
	}
	return p.obj.decls
}

// objectMembers reads the object at open, defining under owner the functions written
// in it. An object is read once.
func (p *parser) objectMembers(open int, owner string) []Member {
	if f, ok := p.obj.found[open]; ok {
		return p.unwritten(open, f.members)
	}
	var out []Member
	drop := func(name string) {
		out = slices.DeleteFunc(out, func(m Member) bool { return m.Name == name })
	}
	p.properties(open, func(from, name, after, end int) {
		if name >= len(p.t) {
			return
		}
		if p.is(name, "...") || p.is(name, "[") {
			out = out[:0] // it may replace any property before it
			return
		}
		if p.t[name].kind == tPunct {
			return
		}
		key := p.t[name].text
		drop(key)
		if (p.is(from, "get") || p.is(from, "set")) && from != name {
			return
		}
		written := func() {
			d, ok := p.definedAt(from)
			if !ok {
				d = p.define("method", key, owner, from, end)
				p.f.Defs[d].Returned = true
				p.obj.defAt[from] = d
			}
			out = append(out, Member{Name: key, Def: d})
		}
		switch {
		case after > end: // { name }
			if p.ident(name) {
				out = append(out, Member{Name: key, Def: -1, Alias: p.name(name, nil)})
			}
		case p.is(after, "(") || p.is(after, "<"):
			if p.is(end, "}") {
				written()
			}
		case p.is(after, ":"):
			v := after + 1
			if p.fnValue(v, end) || p.effectName(v, "Effect") && p.is(v+2, "gen") {
				written()
			} else if p.ident(v) && !reserved[p.t[v].text] {
				if p.chainEnd(v) == end {
					_, path := p.nameChain(v)
					out = append(out, Member{Name: key, Def: -1, Alias: p.name(v, path)})
				}
			}
		}
	})
	for _, name := range p.selfWritten(open) {
		drop(name)
	}
	if p.obj.found == nil {
		p.obj.found = map[int]found{}
	}
	p.obj.found[open] = found{out}
	return p.unwritten(open, out)
}

// definedAt is the definition whose first token is from.
func (p *parser) definedAt(from int) (int, bool) {
	if p.obj.defAt == nil {
		p.obj.defAt = make(map[int]int, len(p.spans))
		for i, s := range p.spans {
			p.obj.defAt[s.from] = i
		}
	}
	d, ok := p.obj.defAt[from]
	return d, ok
}

// returns is the object that every return of b gives, ok when each one is seen.
func (p *parser) returns(b fnBody, owner string) (Object, bool) {
	o := Object{Mode: p.mode(b)}
	var values, found [4]int
	opens := found[:0]
	for _, v := range p.returned(b, values[:0]) {
		open, of, ok := p.literal(v, b, nil, 0)
		if !ok {
			return Object{}, false
		}
		opens, o.Of = append(opens, open), append(o.Of, of...)
	}
	for n, open := range opens {
		got := p.objectMembers(open, owner)
		if n == 0 {
			o.Members = slices.Clone(got)
			continue
		}
		o.Members = slices.DeleteFunc(o.Members, func(m Member) bool {
			return !slices.ContainsFunc(got, func(x Member) bool {
				return x.Name == m.Name && x.Def == m.Def && p.sameExpr(x.Alias, m.Alias)
			})
		})
	}
	return o, len(opens) > 0
}

func (p *parser) sameExpr(a, b int) bool {
	if a == 0 || b == 0 {
		return a == b
	}
	return p.obj.roots[a-1].name == p.obj.roots[b-1].name && slices.Equal(p.f.Exprs[a-1].Path, p.f.Exprs[b-1].Path)
}

// keepObject adds o and returns its index.
func (p *parser) keepObject(o Object) int {
	p.f.Objects = append(p.f.Objects, o)
	return len(p.f.Objects) - 1
}

// shapes reads, once every declaration is known, what the functions return, what
// the tags are given and what the parameter of "X.use" is.
func (p *parser) shapes() {
	makers := len(p.f.Defs)
	if p.effects {
		for _, i := range p.marks.decls {
			if p.t[i].text == "const" && p.ident(i+1) {
				p.constant(i)
			}
		}
	}
	for d := range len(p.f.Defs) {
		def := p.f.Defs[d]
		if def.Kind != "function" || def.Owner != "" || d >= makers && def.Returned ||
			!p.mayReturnObject(p.spans[d].from, p.spans[d].to, nil) {
			continue
		}
		if b, ok := p.mainBody(p.spans[d].from, p.spans[d].to); ok && p.mayReturnObject(b.at, b.end, &b) {
			if o, ok := p.returns(b, def.Name); ok && len(o.Members) > 0 {
				p.returnsOf(d, o)
			}
		}
	}
	calls := false // the file may give a tag an object by a call
	if p.effects {
		for _, b := range p.scopes[p.module()] {
			calls = calls || effectImport(b)
		}
	}
	if !calls {
		// Only "X.of" and "X.use" are left.
		for _, i := range p.marks.ofUse {
			if p.t[i].text == "of" {
				p.provision(i)
			} else {
				p.used(i)
			}
		}
		return
	}
	for i, t := range p.t {
		if t.kind != tIdent {
			continue
		}
		switch t.text {
		case "Effect", "of":
			p.provision(i)
		case "use":
			p.used(i)
		}
		if p.is(i+1, "(") || p.is(i+1, "<") {
			p.giving(i)
		}
	}
}

// fieldValues reads what "this.x = …" and a field's initializer give the fields
// of each class, once the definitions are nested.
func (p *parser) fieldValues() {
	for _, i := range p.marks.this {
		if !p.is(i+1, ".") || !p.ident(i+2) {
			continue
		}
		if last := p.accessEnd(i + 2); last == i+2 {
			if p.is(i+3, "=") {
				p.fieldValue(i)
			}
		} else if last+1 < len(p.t) && assigns[p.t[last+1].text] {
			// A member of what the field holds is another.
			if class := p.classAt(i); class != "" {
				p.setField([2]string{class, p.t[i+2].text}, 0)
			}
		}
	}
	// In the order written, not that of the map: File.Exprs is then the same on
	// every parse.
	for _, f := range p.obj.order {
		if p.obj.inits[f.key] == f.at {
			p.setField(f.key, p.madeBy(f.at, p.exprEnd(f.at)))
		}
	}
}

func (p *parser) returnsOf(d int, o Object) {
	if p.f.Returns == nil {
		p.f.Returns = map[int]int{}
	}
	p.f.Returns[d] = p.keepObject(o)
}

// constant defines "const x = Effect.gen(…)" whose object has functions, and
// "const X = Context.Tag(…)".
func (p *parser) constant(i int) {
	name, j := p.t[i+1].text, i+2
	if p.is(j, ":") {
		j = p.typeEnd(j + 1)
	}
	if !p.is(j, "=") || !p.ident(j+1) || !p.is(j+2, ".") {
		return
	}
	v, scope, from := j+1, p.block(i), p.stmtStart(i)
	end := p.exprEnd(v)
	switch {
	case p.effectName(v, "Effect") && p.is(v+2, "gen") && p.is(v+3, "(") && p.end(v+3) == end:
		b, ok := p.mainBody(v, end)
		if !ok {
			return
		}
		o, ok := p.returns(b, name)
		if !ok || len(o.Members) == 0 {
			return
		}
		d := p.define("function", name, "", from, end)
		p.f.Defs[d].Returned = true
		p.add(scope, name, Binding{Kind: Defined, Def: d})
		p.returnsOf(d, o)
	case scope == p.module() && p.effectName(v, "Context") && (p.is(v+2, "Tag") || p.is(v+2, "GenericTag") || p.is(v+2, "Service")):
		d := p.define("constant", name, "", from, end)
		p.obj.tags = append(p.obj.tags, d)
		p.add(scope, name, Binding{Kind: Defined, Def: d})
	}
}

// keeps are the operators that give on the value of the effect they are piped.
var keeps = map[string]bool{"provide": true, "provideService": true, "provideServiceEffect": true, "withSpan": true, "orDie": true, "tap": true, "tapError": true, "withLogSpan": true, "annotateLogs": true, "annotateSpans": true, "uninterruptible": true}

// provision reads "X.of(object)" and the options of an "Effect.Service" class
// at i.
func (p *parser) provision(i int) {
	switch {
	case p.is(i, "of") && p.is(i-1, ".") && p.ident(i-2) && p.is(i+1, "("):
		first := i - 2
		for p.is(first-1, ".") && p.ident(first-2) {
			first -= 2
		}
		// A global or a local is no tag: "Array.of(1)".
		if b := p.scopes[p.module()][p.t[first].text]; b.Kind != Defined && (b.Kind != Imported || effectImport(b)) {
			return
		}
		_, path := p.nameChain(first)
		// Only an object that is not written in the call is looked for in the
		// function around.
		b := fnBody{at: 0, end: len(p.t) - 1}
		if !p.is(i+2, "{") {
			if around, ok := p.enclosingBody(first); ok {
				b = around
			}
		}
		out := Provide{Tag: p.name(first, path[:len(path)-1]), Object: -1}
		if open, of, ok := p.literal(i+2, b, nil, 0); ok {
			m := p.objectMembers(open, p.f.Exprs[out.Tag-1].last(p.t[first].text))
			out.Object = p.keepObject(Object{Members: m, Of: of})
		}
		p.f.Provides = append(p.f.Provides, out)
	case p.effectName(i, "Effect") && p.is(i+2, "Service") && p.is(i-1, "extends"):
		p.serviceClass(i)
	}
}

func (e Expr) last(root string) string {
	if n := len(e.Path); n > 0 {
		return e.Path[n-1]
	}
	return root
}

// enclosingBody is the innermost function body around token i.
func (p *parser) enclosingBody(i int) (fnBody, bool) {
	p.sortBodies()
	if p.obj.around.at == nil {
		spans := make([]span, len(p.obj.bodies))
		for k, b := range p.obj.bodies {
			spans[k] = span{b.at, b.end}
		}
		p.around = sized(p.around, len(p.t)+1)
		p.obj.around = nest(spans, p.around)
	}
	if k := p.obj.around.at[i]; k >= 0 {
		return p.obj.bodies[k], true
	}
	return fnBody{}, false
}

// provide records the value from v to end that the constructor ctor gives tag.
func (p *parser) provide(tag int, ctor string, v, end int) {
	out := Provide{Tag: tag, Object: -1}
	defer func() { p.f.Provides = append(p.f.Provides, out) }()
	owner := p.f.Exprs[tag-1].last(p.obj.roots[tag-1].name)
	effect := ctor == "effect" || ctor == "scoped"
	// "value.pipe(…)" is the value when every step gives it on.
	last := end
	for k := v; k <= end; k++ {
		if p.is(k, "(") || p.is(k, "{") || p.is(k, "[") {
			k = p.end(k)
			continue
		}
		if !p.is(k, ".") || !p.is(k+1, "pipe") || !p.is(k+2, "(") || p.end(k+2) != end {
			continue
		}
		for a := k + 3; a < end; a++ {
			if !p.effectName(a, "Effect") || !p.is(a+1, ".") || !keeps[p.t[min(a+2, len(p.t)-1)].text] {
				return
			}
			for a < end && !p.is(a, ",") {
				if p.is(a, "(") {
					a = p.end(a)
				}
				a++
			}
		}
		last = k - 1
	}
	body := fnBody{at: v, end: last}
	read := func(b fnBody) {
		if o, ok := p.returns(b, owner); ok {
			out.Object = p.keepObject(o)
		}
	}
	switch {
	case effect && p.effectName(v, "Effect") && p.is(v+2, "gen"):
		if b, ok := p.mainBody(v, last); ok {
			read(b)
		}
	case ctor == "sync":
		if b, ok := p.mainBody(v, last); ok && b.head == v {
			read(b)
		}
	default:
		// A constant of the function around is read here: the index sees the
		// constants of a module alone.
		if v == last && p.ident(v) {
			if _, in, ok := p.declOf(v, 0); ok && in != p.module() {
				body.at = in.from
			}
		}
		if open, of, ok := p.literal(v, body, nil, 0); ok && ctor == "succeed" {
			out.Object = p.keepObject(Object{Members: p.objectMembers(open, owner), Of: of})
			return
		}
		n := p.expr(v, last)
		if n == 0 && p.ident(v) && v == last {
			n = p.name(v, nil)
		}
		if n > 0 {
			e, root := &p.f.Exprs[n-1], p.obj.roots[n-1].name
			e.Yielded = effect
			// A name the file writes, or a member of it, holds more than what it
			// was declared with.
			if e.last(root) != "of" && (effect || len(e.Path) > 0 || e.Called || !p.rewritten(p.module(), root, -1)) {
				out.Value = n
			}
		}
	}
}

// serviceClass reads the options of "Effect.Service<X>()("x", {…})".
func (p *parser) serviceClass(i int) {
	c := i - 2
	for c > 0 && !p.is(c, "class") {
		c--
	}
	if !p.ident(c + 1) {
		return
	}
	j := i + 3
	if p.is(j, "<") {
		if e := p.typeArgs(j); e >= 0 {
			j = e + 1
		}
	}
	if !p.is(j, "(") {
		return
	}
	j = p.end(j) + 1
	if !p.is(j, "(") {
		return
	}
	for k := j + 1; k < p.end(j); k++ {
		if !p.is(k, "{") {
			continue
		}
		p.properties(k, func(_, name, after, end int) {
			ctor := map[string]string{"effect": "effect", "scoped": "scoped", "succeed": "succeed", "sync": "sync"}[p.t[min(name, len(p.t)-1)].text]
			if ctor != "" && p.is(after, ":") {
				p.provide(p.name(c+1, nil), ctor, after+1, end)
			}
		})
		return
	}
}

// used binds the parameter of "X.use((x) => …)" to the service of X.
func (p *parser) used(i int) {
	if !p.is(i, "use") || !p.is(i-1, ".") || !p.ident(i-2) || !p.is(i+1, "(") {
		return
	}
	first := i - 2
	for p.is(first-1, ".") && p.ident(first-2) {
		first -= 2
	}
	j := i + 2
	if p.is(j, "async") {
		j++
	}
	var param, at int
	switch {
	case p.ident(j) && p.is(j+1, "=>"):
		param, at = j, j+2
	case p.is(j, "(") && p.ident(j+1) && p.is(j+2, ")") && p.is(j+3, "=>"):
		param, at = j+1, j+4
	default:
		return
	}
	_, path := p.nameChain(first)
	n := p.addExpr(first, Expr{Path: path[:len(path)-1], Yielded: true})
	head := j
	p.add(p.bodySpan(head, at), p.t[param].text, Binding{Kind: Local, Made: int32(n)})
}

// fieldValue notes what "this.x = …" gives the field x of the class.
func (p *parser) fieldValue(i int) {
	class, v := p.classAt(i), i+4
	if class == "" || p.is(v, "undefined") || p.is(v, "null") {
		return
	}
	p.setField([2]string{class, p.t[i+2].text}, p.madeBy(v, p.exprEnd(v)))
}

func (p *parser) setField(key [2]string, n int) {
	if p.obj.fields == nil {
		p.obj.fields = map[[2]string]int{}
	}
	if old, ok := p.obj.fields[key]; ok && !(old > 0 && n > 0 && p.sameExpr(old, n)) {
		n = -1
	}
	p.obj.fields[key] = n
}

// bindExprs says what each Expr starts at, once every declaration is read.
func (p *parser) bindExprs() {
	for n, r := range p.obj.roots {
		b := p.lookup(r.at, r.name)
		if b.Type != "" {
			t := p.lookup(r.at, b.Type)
			t.Type = b.Type
			b = t
		}
		p.f.Exprs[n].Root = b
	}
	for _, d := range p.obj.tags {
		p.f.Defs[d].Tag = true
	}
}

// compact keeps of f.Exprs what is asked once the uses are dropped: by the
// objects, the tags' places and the exports.
func (f *File) compact() {
	if len(f.Exprs) == 0 {
		return
	}
	var out []Expr
	moved := make([]int, len(f.Exprs)) // 1-based into out, 0: not moved
	keep := func(n int) int {
		if n == 0 {
			return 0
		}
		if to := moved[n-1]; to > 0 {
			return to
		}
		e := f.Exprs[n-1]
		if m := int(e.Root.Made); m > 0 && m != n {
			e.Root.Made = 0
			if r := f.Exprs[m-1]; r.Root.Made == 0 {
				out = append(out, r)
				e.Root.Made = int32(len(out))
			}
		}
		out = append(out, e)
		moved[n-1] = len(out)
		return len(out)
	}
	for i := range f.Objects {
		o := &f.Objects[i]
		for j := range o.Members {
			o.Members[j].Alias = keep(o.Members[j].Alias)
		}
		for j := range o.Of {
			o.Of[j] = keep(o.Of[j])
		}
	}
	for i := range f.Provides {
		f.Provides[i].Tag, f.Provides[i].Value = keep(f.Provides[i].Tag), keep(f.Provides[i].Value)
	}
	var made []string
	for name, b := range f.Exports {
		if b.Made > 0 {
			made = append(made, name)
		}
	}
	slices.Sort(made)
	for _, name := range made {
		b := f.Exports[name]
		b.Made = int32(keep(int(b.Made)))
		f.Exports[name] = b
	}
	f.Exprs = slices.Clip(out)
}

// receiverExpr is the value of the parentheses that close at o: "(yield* X)" or
// the call "f()".
func (p *parser) receiverExpr(o int) int {
	k := p.match[o]
	if k < 0 {
		return 0
	}
	if p.is(k+1, "yield") || p.is(k+1, "await") {
		return p.expr(k+1, o-1)
	}
	first := k - 1
	if !p.ident(first) {
		return 0
	}
	for p.is(first-1, ".") && p.ident(first-2) {
		first -= 2
	}
	if p.is(first-1, ".") || p.is(first-1, "?.") || p.is(first-1, "new") {
		return 0
	}
	return p.expr(first, o)
}

// serviceTag marks the class of q when its base name.member is a tag of the
// "effect" library.
func (p *parser) serviceTag(q pending, name, member string) {
	b := p.lookup(q.at, name)
	if !effectImport(b) || !(name == "Context" && (member == "Tag" || member == "Service") || name == "Effect" && member == "Service") {
		return
	}
	if c := p.lookup(q.at, q.recvName); c.Kind == Defined && c.Def < len(p.f.Defs) {
		p.f.Defs[c.Def].Tag = true
	}
}
