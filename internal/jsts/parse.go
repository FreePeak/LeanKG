// Package jsts reads one TypeScript or JavaScript file: its definitions, its
// imports and exports, and every use of a name with what that name is bound to.
//
// It is a token walker, not a type checker. What it cannot bind it reports as
// unbound, loose or an unknown receiver, so a reader can list those uses instead
// of guessing. A parse never fails: unknown syntax only loses precision, and a
// file it cannot get through is marked Incomplete.
package jsts

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"sync"
)

type span struct{ from, to int }

type parser struct {
	obj    objects
	marks  marks
	t      []token
	plain  map[int]string // see lexer
	match  []int          // bracket partner, -1 when unmatched
	skip   []bool         // a token that is no use: a type, a declaration, a key
	scopes map[span]map[string]Binding
	nest   nesting // of scopes
	defs   nesting // of Defs
	blocks []span  // the innermost brace body around each token
	spans  []span  // tokens of Defs[i]
	fields []field // class field types
	f      *File
	pend   []pending // names read before every declaration is known
	// typed is set for TypeScript, the only one with type argument lists.
	typed bool
	// nsEnd is where the namespaces opened so far end: what is exported before
	// it is a namespace's member and no export of the file.
	nsEnd int
	// loaded holds, by the first token of an arrow's parameters, the module that
	// "import().then" hands to it.
	loaded map[int]*Binding
	// under holds, by the token of a use, the property name it is stored under.
	under map[int]string
	// passed holds, by the token of a name, where its value is handed to.
	passed map[int]handed
	// declared holds the contextual words that this file binds.
	declared map[string]bool
	unheld   []unheld // the variables of the module that no definition holds
	// instances is, by constant of the module, and newDefaults by export, the
	// class it is surely one of.
	instances, newDefaults map[string]string
	// cjsNames holds the names that a CommonJS assignment exports.
	cjsNames map[string]bool
	sites    siteState
	// inScope is the storage of nest, around that of obj.around.
	inScope, around []int
	// argBuf is the storage of argSpans.
	argBuf []span
	// What the types of the file take from elsewhere, what its classes and
	// interfaces say they are one of, and where its symbols are written
	// (types.go). infers are the names "infer" has given so far.
	typeUses    []typeUse
	heritages   []heritage
	symbolSpans []symbolSpan
	namespaces  map[int]bool // by the "{" of their body
	funcBodies  map[int]bool // the "{" of each function body (returned.go)
	// classBodies is, by the "{" of a class body, its members that were read.
	classBodies map[int]*classBody
	// paramScopes is, by the last token of a function, what its parameters are
	// bound over.
	paramScopes map[int]span
	// created holds the names that a declaration sets to "new C()", and
	// memberWrites what is written of a name in one scope.
	created      map[string]bool
	memberWrites map[declared]writtenMembers
	infers       []string
	// effects is set once a name of the "effect" library is bound.
	effects bool
	// writes is, by name, where it is written (writes.go); nil until asked.
	writes map[string][]int
	budget
}

type field struct{ class, name, typ string }

// handed is where a value goes: an argument of the call whose callee is at into,
// or the attribute prop of the element named there. into -1: a returned array.
type handed struct {
	into int
	prop string
}

// handedOver marks a pending name that is given to a call whose result is exported.
const handedOver = -2

type pending struct {
	at       int // token
	ref      int // index into f.Refs, -1 for an export or a class, or handedOver
	export   string
	name     string
	recvName string
}

// scratch is the storage of one parse that is one entry per token. It is reused
// from file to file: allocated anew, it and File.Refs were most of what a run
// over a large project threw away. A File holds none of it.
type scratch struct {
	toks      []token
	match, at []int
	skip      []bool
	blocks    []span
	pend      []pending
	inScope   []int
	around    []int
	argBuf    []span
	bodies    []fnBody
	roots     []exprAt
	exprs     []Expr
	order     []fieldInit
	marks     marks
}

var scratches = sync.Pool{New: func() any { return new(scratch) }}

// refBuffers holds the Refs of released files.
var refBuffers sync.Pool

// Storage of more entries than this is not kept for the next file: one huge file
// would leave it in every later one.
const (
	keptTokens = 1 << 16
	keptRefs   = 1 << 13
)

// Release drops the uses of f, and the symbols that hold them, for a run that
// has read them: their storage goes to a later Parse.
func (f *File) Release() {
	f.compact()
	if n := cap(f.Refs); n > 0 && n <= keptRefs {
		clear(f.Refs)
		refs := f.Refs[:0]
		refBuffers.Put(&refs)
	}
	f.Refs, f.Stored, f.Handed, f.Decorated, f.Symbols = nil, nil, nil, nil, nil
}

// sized is buf as a slice of n entries of any content, or a new one.
func sized[T any](buf []T, n int) []T {
	if cap(buf) < n {
		return make([]T, n)
	}
	return buf[:n]
}

// Parse reads one file. jsx is set for tsx, jsx and js sources, typed for ts and
// tsx ones.
func Parse(src []byte, jsx, typed bool) *File { return ParseSites(src, jsx, typed, nil) }

// ParseSites is Parse that also records what may register a handler, as want
// says; nil records nothing.
func ParseSites(src []byte, jsx, typed bool, want Want) (f *File) {
	empty := func() *File { return &File{Exports: map[string]Binding{}, Extends: map[string]Binding{}} }
	// A spent budget, and any fault of the parser on odd input, gives the file up.
	defer func() {
		if recover() != nil {
			f = empty()
			f.Incomplete = true
		}
	}()
	sc := scratches.Get().(*scratch)
	defer func() {
		if cap(sc.toks) <= keptTokens {
			scratches.Put(sc)
		}
	}()
	toks, attrs, plain, lost := lex(string(src), jsx, sc.toks)
	sc.toks = toks
	n := len(toks)
	p := &parser{t: toks, plain: plain, typed: typed, f: empty(), budget: budget{baseSteps + parseStepsPerWord*n}}
	p.f.Incomplete = lost
	sc.match, sc.skip, sc.blocks, sc.at = sized(sc.match, n), sized(sc.skip, n), sized(sc.blocks, n), sized(sc.at, n+1)
	clear(sc.skip)
	p.match, p.skip, p.blocks = sc.match, sc.skip, sc.blocks
	sc.marks.reset()
	p.marks, p.around, p.argBuf = sc.marks, sc.around, sc.argBuf
	p.pend = sc.pend[:0]
	if n > keptTokens {
		// A huge file is given its room at once: a list that grows is held twice.
		p.f.Refs, p.pend = make([]Ref, 0, n/4), make([]pending, 0, n/4)
	} else if refs, ok := refBuffers.Get().(*[]Ref); ok {
		p.f.Refs = *refs
	}
	p.brackets()
	p.scopes, p.declared = map[span]map[string]Binding{}, map[string]bool{}
	p.under, p.loaded = map[int]string{}, map[int]*Binding{}
	p.namespaces, p.funcBodies = map[int]bool{}, map[int]bool{}
	p.classBodies, p.paramScopes = map[int]*classBody{}, map[int]span{}
	p.created, p.memberWrites = map[string]bool{}, map[declared]writtenMembers{}
	p.passed = map[int]handed{}
	if want != nil {
		p.sites.want, p.sites.anywhere = want, want("")
		p.interest(allCalls)
	}
	p.obj.bodies, p.obj.roots, p.f.Exprs = sc.bodies[:0], sc.roots[:0], sc.exprs[:0]
	p.obj.order = sc.order[:0]
	for i := 0; i < n; i++ {
		p.declare(i)
	}
	sc.inScope = sized(sc.inScope, n+1)
	p.inScope = sc.inScope
	p.shapes()
	p.defs = nest(p.spans, sc.at)
	p.fieldValues()
	for _, a := range attrs {
		from := a.group + 1
		if a.name == "..." {
			from++
		}
		p.hand(from, p.end(a.group)-1, handed{a.tag, a.name})
	}
	// Every name is declared by now: a use asks what its receiver is bound to.
	p.nestScopes(p.inScope)
	for i := 0; i < n; i++ {
		p.use(i)
	}
	p.noteTypes()
	p.bind()
	p.bindExprs()
	p.collectSites()
	sc.pend, sc.bodies, sc.roots = p.pend, p.obj.bodies, p.obj.roots
	sc.marks, sc.around, sc.argBuf, sc.exprs = p.marks, p.around, p.argBuf, p.f.Exprs
	sc.order = p.obj.order
	clear(sc.order)
	// The File keeps a copy of its own size.
	p.f.Exprs = nil
	if len(sc.exprs) > 0 {
		p.f.Exprs = slices.Clone(sc.exprs)
		clear(sc.exprs)
	}
	p.f.own()
	return p.f
}

func (p *parser) brackets() {
	var open []int
	for i, t := range p.t {
		p.match[i] = -1
		if t.kind != tPunct {
			continue
		}
		switch t.text {
		case "(", "[", "{":
			open = append(open, i)
			bound(len(open), maxDepth)
		case ")", "]", "}":
			want := "{"
			switch t.text {
			case ")":
				want = "("
			case "]":
				want = "["
			}
			for len(open) > 0 {
				j := open[len(open)-1]
				open = open[:len(open)-1]
				if p.t[j].text == want {
					p.match[i], p.match[j] = j, i
					break
				}
			}
		}
	}
	stack := []span{{0, len(p.t)}}
	for i, t := range p.t {
		for len(stack) > 1 && stack[len(stack)-1].to < i {
			stack = stack[:len(stack)-1]
		}
		p.blocks[i] = stack[len(stack)-1]
		if t.kind == tPunct {
			switch t.text {
			case "{":
				stack = append(stack, span{i, p.end(i)})
				fallthrough
			case "(", ")", "[", "]", "}":
				p.f.Incomplete = p.f.Incomplete || p.match[i] < 0
			}
		}
		p.note(i)
	}
}

// is reports whether token i is the punctuation or word s.
func (p *parser) is(i int, s string) bool {
	p.spend(1)
	return i >= 0 && i < len(p.t) && p.t[i].text == s && p.t[i].kind != tString
}

func (p *parser) ident(i int) bool { return i >= 0 && i < len(p.t) && p.t[i].kind == tIdent }

// end is the partner of the bracket at i, or the last token.
func (p *parser) end(i int) int {
	if i >= 0 && i < len(p.t) && p.match[i] >= 0 {
		return p.match[i]
	}
	return len(p.t) - 1
}

func (p *parser) mark(from, to int) {
	for i := max(from, 0); i <= to && i < len(p.t); i++ {
		p.skip[i] = true
	}
}

func (p *parser) line(i int) int {
	return int(p.t[max(0, min(i, len(p.t)-1))].line)
}

// typeArgs returns the ">" that closes the type argument list opened at i, or -1
// when the "<" there is a comparison, as every one in JavaScript is.
func (p *parser) typeArgs(i int) int {
	if !p.typed {
		return -1
	}
	depth := 0
	for j := i; j < len(p.t); j++ {
		p.spend(1)
		t := p.t[j]
		if t.kind != tPunct {
			continue
		}
		switch t.text {
		case "<":
			depth++
		case ">":
			depth--
			if depth == 0 {
				return j
			}
		case "(", "[", "{":
			j = p.end(j)
		case ".", ",", "|", "&", "=>", "?", ":", "=", "-":
		default:
			return -1
		}
	}
	return -1
}

// angle reads the "<…>" at i that no declaration took: the type parameters of
// an arrow, the type arguments of a call, a tagged template, a JSX element or a
// name that is not called, or the type of an assertion.
func (p *parser) angle(i int) {
	c := p.typeArgs(i)
	if c < 0 || !p.onlyTypes(i, c) {
		return
	}
	// after: a value ends before the "<", which "x.default" is too.
	after := p.ident(i-1) && (!reserved[p.t[i-1].text] || p.is(i-1, "this") || p.is(i-2, ".")) ||
		i > 0 && p.t[i-1].kind != tIdent && p.t[i-1].kind != tPunct || p.is(i-1, ")") || p.is(i-1, "]") || p.is(i-1, "!")
	if (!after || p.is(i-1, "async")) && p.is(c+1, "(") {
		j := p.end(c+1) + 1
		if p.is(j, ":") {
			j = p.typeEnd(j + 1)
		}
		if p.is(j, "=>") { // a generic arrow
			p.mark(i, c)
			p.typeParams(i, c, span{i, max(c, p.bodySpan(i, j+1).to)})
			return
		}
	}
	// next is what follows: after a value the arguments of a call, or what no
	// value starts with; else what is asserted.
	next, called := c+1, p.is(c+1, "(") || p.template(c+1)
	ends := next >= len(p.t) || p.t[next].nl && p.t[next].kind == tIdent ||
		p.is(next, ";") || p.is(next, ")") || p.is(next, ",") || p.is(next, "]") || p.is(next, "}") || p.is(next, "?.") ||
		p.is(next, "as") || p.is(next, "satisfies")
	starts := next < len(p.t) && (p.t[next].kind != tPunct || p.is(next, "(") || p.is(next, "[") || p.is(next, "{") ||
		p.is(next, "<") || p.is(next, "!") || p.is(next, "-") || p.is(next, "+") || p.is(next, "~"))
	if after && (called || ends) || !after && starts {
		p.mark(i, c)
		p.typeList(i+1, c)
	}
}

// onlyTypes reports that nothing between the "<" at i and the ">" at c can run:
// "a < b ? f() : c > (d)" is no type argument list.
func (p *parser) onlyTypes(i, c int) bool {
	for j := i + 1; j < c; j++ {
		switch {
		case p.is(j, "{"), p.is(j, "["):
			j = p.end(j)
		case p.is(j, "("):
			if p.ident(j-1) && !p.is(j-1, "import") && !p.is(j-1, "extends") && !p.is(j-1, "new") && !p.is(j-1, "keyof") {
				return false
			}
			j = p.end(j)
		case p.is(j, "?"), p.is(j, ":"), p.is(j, "="), p.is(j, "-"):
			return false
		}
	}
	return true
}

// skipType marks the type that starts at i, reads its names, and returns the
// token after it.
func (p *parser) skipType(i int) int {
	j := p.typeEnd(i)
	p.mark(i, j-1)
	p.readType(i, j-1)
	return j
}

// readType reads the names of the type from i to end.
func (p *parser) readType(i, end int) {
	if p.typed && i <= end && i < len(p.t) {
		p.typeAt(i)
	}
}

func (p *parser) typeEnd(i int) int {
	j := i
	if p.is(j, "|") || p.is(j, "&") {
		j++
	}
	switch {
	case p.is(j, "("):
		j = p.end(j) + 1
		if p.is(j, "=>") {
			return p.typeEnd(j + 1)
		}
	case p.is(j, "<"):
		if c := p.typeArgs(j); c >= 0 {
			return p.typeEnd(c + 1)
		}
		return j
	case p.is(j, "{"), p.is(j, "["):
		j = p.end(j) + 1
	case p.is(j, "-"):
		j += 2
	case p.is(j, "typeof"), p.is(j, "keyof"), p.is(j, "readonly"), p.is(j, "unique"), p.is(j, "infer"), p.is(j, "asserts"), p.is(j, "new"), p.is(j, "abstract"):
		return p.typeEnd(j + 1)
	case p.template(j): // each ${} of a template type follows it in parentheses
		for j++; p.is(j, "("); {
			j = p.end(j) + 1
		}
	case j < len(p.t) && p.t[j].kind != tPunct:
		j++
		for p.is(j, ".") {
			j += 2
		}
		if p.is(j, "(") && p.is(j-1, "import") {
			j = p.end(j) + 1
		}
		if p.is(j, "<") {
			if c := p.typeArgs(j); c >= 0 {
				j = c + 1
			}
		}
	default:
		return j
	}
	for {
		switch {
		case p.is(j, "[") && !p.t[j].nl:
			j = p.end(j) + 1
		case p.is(j, "|"), p.is(j, "&"):
			return p.typeEnd(j)
		case p.is(j, "is") && !p.t[j].nl:
			return p.typeEnd(j + 1)
		case p.is(j, "extends"):
			j = p.typeEnd(j + 1)
			if p.is(j, "?") {
				j = p.typeEnd(j + 1)
				if p.is(j, ":") {
					j = p.typeEnd(j + 1)
				}
			}
			return j
		default:
			return j
		}
	}
}

// exprEnd is the last token of the expression that starts at i.
func (p *parser) exprEnd(i int) int {
	for j := i; j < len(p.t); j++ {
		p.spend(1)
		t := p.t[j]
		if j > i && t.nl && (t.kind == tIdent || t.text == "@") && p.canEnd(j-1) &&
			t.text != "in" && t.text != "instanceof" && t.text != "as" && t.text != "satisfies" {
			return j - 1
		}
		// The commas between the type arguments of a type end no expression: that
		// of "as" and "satisfies", and the return type of an arrow.
		if j > i && !t.nl && (t.text == "as" || t.text == "satisfies") && p.canEnd(j-1) {
			j = max(j, p.typeEnd(j+1)-1)
			continue
		}
		if t.kind != tPunct {
			continue
		}
		switch t.text {
		case "(", "[", "{":
			j = p.end(j)
			if t.text == "(" && p.is(j+1, ":") {
				if k := p.typeEnd(j + 2); p.is(k, "=>") {
					j = k
				}
			}
		case ")", "]", "}", ";", ",":
			return j - 1
		case "<":
			if c := p.typeArgs(j); c >= 0 && (p.is(c+1, "(") || p.is(c+1, "{")) {
				j = c
			}
		}
	}
	return len(p.t) - 1
}

func (p *parser) canEnd(i int) bool {
	if i < 0 {
		return false
	}
	t := p.t[i]
	if t.kind == tPunct {
		return t.text == ")" || t.text == "]" || t.text == "}"
	}
	return t.text != "return" && t.text != "await" && t.text != "new"
}

// block is the innermost brace body around token i, or the whole file.
func (p *parser) block(i int) span {
	if i < 0 || i >= len(p.blocks) {
		return span{0, len(p.t)}
	}
	return p.blocks[i]
}

// add binds name over s.
func (p *parser) add(s span, name string, b Binding) {
	if p.scopes[s] == nil {
		p.scopes[s] = map[string]Binding{}
	}
	p.scopes[s][name] = b
	p.effects = p.effects || effectImport(b)
	if contextual[name] {
		p.declared[name] = true
	}
}

// nesting answers which of a set of properly nested spans is innermost at a
// token, and which one holds it, so a lookup costs the depth and not the number
// of spans.
type nesting struct {
	spans  []span
	at     []int // innermost span of each token, -1 outside every span
	parent []int
}

// at has one entry per token and one more, and is filled.
func nest(spans []span, at []int) nesting {
	n := nesting{spans: spans, at: at, parent: make([]int, len(spans))}
	order := make([]int, len(spans))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int {
		return cmp.Or(cmp.Compare(spans[a].from, spans[b].from), cmp.Compare(spans[b].to, spans[a].to))
	})
	var open []int
	next := 0
	for t := range n.at {
		for len(open) > 0 && spans[open[len(open)-1]].to < t {
			open = open[:len(open)-1]
		}
		for ; next < len(order) && spans[order[next]].from <= t; next++ {
			i := order[next]
			n.parent[i] = -1
			if len(open) > 0 {
				n.parent[i] = open[len(open)-1]
			}
			if spans[i].to >= t {
				open = append(open, i)
			}
		}
		n.at[t] = -1
		if len(open) > 0 {
			n.at[t] = open[len(open)-1]
		}
	}
	return n
}

// nestScopes nests the scopes into p.nest, again only when one was added.
func (p *parser) nestScopes(at []int) {
	if len(p.nest.spans) != len(p.scopes) || p.nest.at == nil {
		p.nest = nest(slices.Collect(maps.Keys(p.scopes)), at)
	}
}

// module is the scope of the whole file.
func (p *parser) module() span { return span{0, len(p.t)} }

func (p *parser) define(kind, name, owner string, from, to int) int {
	bound(len(p.f.Defs)+1, maxDefs)
	p.f.Defs = append(p.f.Defs, Def{Kind: kind, Name: name, Owner: owner, Start: p.line(from), End: p.line(to)})
	p.spans = append(p.spans, span{from, to})
	return len(p.f.Defs) - 1
}

// stmtStart backs up from the keyword at i over the modifiers of its statement.
func (p *parser) stmtStart(i int) int {
	for i > 0 {
		switch p.t[i-1].text {
		case "export", "default", "declare", "async", "abstract":
			i--
		default:
			return i
		}
	}
	return i
}

func (p *parser) declare(i int) {
	t := p.t[i]
	if t.kind == tPunct {
		switch {
		case t.text == "(" && !p.skip[i]:
			p.arrow(i)
		case t.text == "{" && !p.skip[i] && p.objectStart(i):
			p.object(i, "")
		case t.text == "<" && !p.skip[i]:
			p.angle(i)
		}
		return
	}
	if t.kind != tIdent || p.skip[i] || p.is(i-1, ".") || p.is(i-1, "?.") || p.is(i+1, ":") {
		return
	}
	switch t.text {
	case "import":
		if !p.is(i+1, "(") && !p.is(i+1, ".") {
			p.importDecl(i)
		} else if from, _ := p.then(i); from >= 0 {
			p.loaded[from] = &Binding{Kind: Imported, Spec: p.t[i+2].text, Name: "*"}
		}
	case "export":
		if i >= p.nsEnd {
			p.f.Module = p.f.Module || p.block(i) == p.module()
			p.exportDecl(i)
		}
	case "function":
		p.function(i)
	case "class":
		p.class(i)
	case "const", "let", "var":
		if p.is(i+1, "enum") {
			return
		}
		p.variables(i)
	case "exports":
		p.commonJS(i, i)
	case "global":
		p.f.Augments = p.f.Augments || p.is(i-1, "declare") && p.is(i+1, "{")
	case "interface", "enum", "namespace", "module":
		if t.text == "module" && p.is(i+1, ".") && p.is(i+2, "exports") {
			p.commonJS(i, i+2)
			return
		}
		// The name is on the keyword's line: "return namespace" ends there.
		if p.ident(i+1) && (!p.t[i+1].nl || t.text == "interface" || t.text == "enum") {
			p.typeBody(i)
		}
	case "type":
		j := i + 2
		if p.is(j, "<") {
			if c := p.typeArgs(j); c >= 0 {
				j = c + 1
			}
		}
		if p.ident(i+1) && p.is(j, "=") {
			p.mark(i, j)
			if p.typed {
				p.aliasDecl(i, j)
			} else {
				p.skipType(j + 1)
			}
		}
	case "catch":
		if p.is(i+1, "(") {
			c := p.end(i + 1)
			p.params(i+1, c, span{i + 1, p.end(c + 1)}, "")
		}
	case "as", "satisfies":
		if !t.nl && p.canEnd(i-1) {
			p.skip[i] = true
			if p.is(i+1, "const") {
				p.mark(i+1, i+1) // "as const" declares nothing
			} else {
				p.skipType(i + 1)
			}
		}
	default:
		if p.is(i+1, "=>") { // x => …
			p.skip[i] = true
			b := Binding{Kind: Local}
			if from := p.loaded[i]; from != nil {
				b = *from
			}
			p.add(p.body(i, i+2), t.text, b)
		}
	}
}

// commonJS defines the functions that "exports.x = …" and "module.exports = …",
// starting at i with "exports" at token at, declare.
func (p *parser) commonJS(i, at int) {
	define := func(name, as string, from, value, end int) {
		if p.fnValue(value, end) {
			p.f.Exports[as] = Binding{Kind: Defined, Def: p.define("function", name, "", from, end)}
		}
	}
	switch {
	case p.is(at+1, ".") && p.ident(at+2) && p.is(at+3, "="):
		define(p.t[at+2].text, p.t[at+2].text, i, at+4, p.exprEnd(at+4))
	case at == i || !p.is(at+1, "="): // "exports = …" exports nothing
	case p.is(at+2, "{"):
		p.properties(at+2, func(from, name, after, end int) {
			switch {
			case !p.ident(name):
			case p.is(after, "("):
				p.f.Exports[p.t[name].text] = Binding{Kind: Defined, Def: p.define("function", p.t[name].text, "", from, end)}
			case p.is(after, ":"):
				define(p.t[name].text, p.t[name].text, from, after+1, end)
			}
		})
	default:
		// A named function expression is what "require" returns.
		v := at + 2
		for p.is(v, "async") {
			v++
		}
		n := v + 1
		if p.is(n, "*") {
			n++
		}
		if p.is(v, "function") && p.ident(n) {
			end := p.exprEnd(at + 2)
			d := p.define("function", p.t[n].text, "", i, end)
			p.add(p.module(), p.t[n].text, Binding{Kind: Defined, Def: d})
		}
	}
}

// typeBody reads the interface, enum or namespace at i. The body of an enum or
// a namespace runs unless it is only declared, so it is walked like any code.
func (p *parser) typeBody(i int) {
	j := i + 2
	for j < len(p.t) && !p.is(j, "{") {
		j++
	}
	end := p.end(j)
	declared := p.is(i-1, "declare") || p.is(i-2, "declare") || p.is(p.stmtStart(i), "declare")
	if text := p.t[i].text; (text == "namespace" || text == "module") && p.ident(i+1) {
		p.vagueType(p.block(i), p.t[i+1].text)
	}
	switch {
	case p.t[i].text == "interface":
		p.mark(i, p.end(j))
		if p.typed && p.ident(i+1) {
			p.interfaceDecl(i)
		}
	case declared:
		p.mark(i, p.end(j))
		switch {
		case !p.typed:
		case p.t[i].text == "enum":
			p.enumDecl(i, end)
		default:
			p.ambient(j+1, end)
		}
	case p.t[i].text == "enum":
		p.mark(i, j)
		if p.typed {
			p.enumDecl(i, end)
		}
		// A member's name is no use, and it hides the name in the other members.
		// An unclosed body would be read again for each enum inside it.
		for k := j + 1; p.match[min(j, len(p.t)-1)] >= 0 && k < end; k++ {
			if p.t[k].kind == tIdent || p.t[k].kind == tString {
				p.skip[k] = true
				p.add(span{j, end}, p.t[k].text, Binding{Kind: Local})
			}
			for k < end && !p.is(k, ",") {
				if p.is(k, "(") || p.is(k, "[") || p.is(k, "{") {
					k = p.end(k)
				}
				k++
			}
		}
	default:
		p.mark(i, j)
		p.nsEnd = max(p.nsEnd, end)
		p.namespaces[j] = true
	}
}

// body is the scope of a function whose head starts at from and whose body
// starts at i.
func (p *parser) body(from, i int) span {
	if n := len(p.obj.bodies); n == 0 || p.obj.bodies[n-1].at != i {
		p.fnBodyAt(from, i)
	}
	return span{from, p.obj.bodies[len(p.obj.bodies)-1].end}
}

// bodySpan is body of a function that is already read: shapes may not add one,
// as the bodies are searched in order.
func (p *parser) bodySpan(from, i int) span {
	if p.is(i, "{") {
		return span{from, p.end(i)}
	}
	return span{from, p.exprEnd(i)}
}

// arrow reads "(…) => …" at i.
func (p *parser) arrow(i int) {
	c := p.end(i)
	j := c + 1
	if p.is(j, ":") {
		if k := p.typeEnd(j + 1); p.is(k, "=>") {
			p.mark(j, k-1)
			p.readType(j+1, k-1)
			j = k
		}
	}
	if p.is(j, "=>") {
		p.params(i, c, p.body(i, j+1), "")
	}
}

// params binds the parameter list between the parentheses at open and close over
// s. Fields of class are recorded for constructor parameter properties.
func (p *parser) params(open, close int, s span, class string) {
	p.paramScopes[s.to] = s
	place := 0
	for i := open + 1; i < close; i++ {
		property, decorated := false, p.is(i, "@")
		for i = p.decorators(i); p.is(i, "public") || p.is(i, "private") || p.is(i, "protected") || p.is(i, "readonly") || p.is(i, "override"); i = p.decorators(i + 1) {
			p.skip[i], property = true, true
		}
		if p.is(i, "...") {
			i++
		}
		var names []string
		switch {
		case p.is(i, "{"), p.is(i, "["):
			p.pattern(i, s, p.loaded[open], 0)
			i = p.end(i) + 1
		case p.ident(i):
			p.skip[i] = true
			names = append(names, p.t[i].text)
			i++
		}
		if p.is(i, "?") {
			i++
		}
		typ := ""
		if p.is(i, ":") {
			typ = p.typeName(i + 1)
			// The compiler hands the type of a decorated parameter to the
			// framework, so its name stays a use.
			if decorated {
				end := p.typeEnd(i + 1)
				p.readType(i+1, end-1)
				i = end
			} else {
				i = p.skipType(i + 1)
			}
		}
		// The place among the arguments: a pattern takes one, "this" none.
		if len(names) != 1 || names[0] != "this" {
			place++
		}
		for _, n := range names {
			if p.sites.wanted != nil {
				p.sites.params[initKey{s, n}] = place
			}
			switch from := p.loaded[open]; {
			case from != nil:
				p.add(s, n, *from)
			case n != "this":
				p.add(s, n, Binding{Kind: Local, Type: typ})
			}
			if property && class != "" {
				p.fields = append(p.fields, field{class, n, typ})
				if p.sites.want != nil {
					if p.f.Props == nil {
						p.f.Props = map[string]int{}
					}
					p.f.Props[strings.Clone(class+"."+n)] = place
				}
			}
		}
		for i < close && !p.is(i, ",") {
			if p.is(i, "(") || p.is(i, "[") || p.is(i, "{") {
				i = p.end(i)
			}
			i++
		}
	}
}

// surely is the class that a constant annotated at annotated (-1: not) and set
// to the tokens from start to end is one of, else "". The value has to be
// "new C(…)" and nothing more, and an annotation C alone: under another one the
// compiler names a member of that type while the run takes C's.
func (p *parser) surely(annotated, start, end int) string {
	if !p.is(start, "new") {
		return ""
	}
	c, k := p.typeName(start+1), start+2
	if a := p.typeArgs(k); p.is(k, "<") && a >= 0 {
		k = a + 1
	}
	if k <= end && (!p.is(k, "(") || p.end(k) != end) {
		return ""
	}
	if annotated >= 0 {
		k = annotated + 1
		if a := p.typeArgs(k); p.is(k, "<") && a >= 0 {
			k = a + 1
		}
		if p.typeName(annotated) != c || !p.is(k, "=") {
			return ""
		}
	}
	return c
}

// note puts class under name, when there is one.
func note(m *map[string]string, name, c string) {
	if c == "" {
		return
	}
	if *m == nil {
		*m = map[string]string{}
	}
	(*m)[name] = c
}

// cjsExport notes a name that a CommonJS assignment exports.
func (p *parser) cjsExport(name string) {
	if p.cjsNames == nil {
		p.cjsNames = map[string]bool{}
	}
	p.cjsNames[name] = true
}

// typeName is the plain class name of the type at i, or "".
func (p *parser) typeName(i int) string {
	if !p.ident(i) || p.is(i+1, ".") {
		return ""
	}
	return p.t[i].text
}

// pattern binds a destructuring pattern. from is nil when the destructured value
// cannot be seen into.
func (p *parser) pattern(open int, s span, from *Binding, made int) {
	object := p.is(open, "{")
	p.skip[open] = true
	for i := open + 1; i < p.end(open); i++ {
		if p.is(i, "...") {
			i++
		}
		key := ""
		if object && i+1 < len(p.t) && p.t[i].kind != tPunct && p.is(i+1, ":") {
			key = p.t[i].text
			p.skip[i] = true
			i += 2
		}
		switch {
		case p.is(i, "{"), p.is(i, "["):
			p.pattern(i, s, nil, 0)
			i = p.end(i)
		case p.ident(i):
			name := p.t[i].text
			if key == "" {
				key = name
			}
			p.skip[i] = true
			set := made
			if set > 0 && p.rewritten(s, name, i) {
				set = 0
			}
			switch {
			case !object:
				p.add(s, name, Binding{Kind: Local})
			case from != nil:
				b := *from
				b.Name = key
				p.add(s, name, b)
			default:
				p.add(s, name, Binding{Kind: Loose, Name: key, Made: int32(set)})
				p.ref(Ref{Line: p.line(i), Name: key, RecvKind: Unknown}, i, "")
			}
		}
		for i+1 < p.end(open) && !p.is(i+1, ",") {
			i++
			if p.is(i, "(") || p.is(i, "[") || p.is(i, "{") {
				i = p.end(i)
			}
		}
		i++
	}
}

// head reads "<T>(params): R {body}" at i and binds the parameters. It returns
// the last token it read, and whether that ends a body: an overload has none,
// and its return type is read here so that nothing takes it for code.
func (p *parser) head(i, from int, class string) (int, bool) {
	lt, gt := -1, -1
	if p.is(i, "<") {
		if c := p.typeArgs(i); c >= 0 {
			p.mark(i, c)
			lt, gt, i = i, c, c+1
		}
	}
	if !p.is(i, "(") {
		return i, false
	}
	c := p.end(i)
	j := c + 1
	if p.is(j, ":") {
		j = p.skipType(j + 1)
	}
	if lt >= 0 { // over the parameters and the body that they are of
		s := span{lt, max(c, j-1)}
		if p.is(j, "{") {
			s = span{min(from, lt), p.end(j)}
		}
		p.typeParams(lt, gt, s)
	}
	if !p.is(j, "{") {
		p.params(i, c, span{i, c}, class)
		p.skip[i] = true
		return max(j, c+1) - 1, false
	}
	p.skip[i] = true
	p.fnBodyAt(i, j)
	p.params(i, c, span{from, p.end(j)}, class)
	return p.end(j), true
}

func (p *parser) function(i int) {
	j := i + 1
	if p.is(j, "*") {
		j++
	}
	name := ""
	if p.ident(j) {
		name = p.t[j].text
		p.skip[j] = true
		j++
	}
	from := p.stmtStart(i)
	end, body := p.head(j, i, "")
	// A named function expression is the value of a declaration or property,
	// which defines it.
	if name == "" || !body || p.is(from-1, "=") || p.is(from-1, ":") || p.is(from-1, "(") {
		return
	}
	d := p.define("function", name, "", from, end)
	p.add(p.block(from), name, Binding{Kind: Defined, Def: d})
}

func (p *parser) class(i int) {
	j := i + 1
	name := ""
	if p.ident(j) && !p.is(j, "extends") && !p.is(j, "implements") {
		name = p.t[j].text
		p.skip[j] = true
		j++
	}
	// "extends ns.Base" is base Base of through ns. No binding is named ".", so
	// a longer chain stays open.
	base, through := "", ""
	// The type parameters, and the lists of types that the head names.
	lt, args, implemented := -1, []int(nil), -1
	if p.is(j, "<") {
		lt = j
	}
	for j < len(p.t) && !p.is(j, "{") {
		switch {
		case p.is(j, "<"):
			if c := p.typeArgs(j); c >= 0 {
				p.mark(j, c)
				if j != lt {
					args = append(args, j)
				}
				j = c
			}
		case p.is(j, "extends") && p.ident(j+1):
			base = p.t[j+1].text
			for p.is(j+2, ".") && p.ident(j+3) {
				if through == "" {
					through = base
				} else {
					through = "."
				}
				base = p.t[j+3].text
				j += 2
			}
			j++
		case p.is(j, "implements"):
			implemented = j + 1
			for j+1 < len(p.t) && !p.is(j+1, "{") {
				j++
				p.skip[j] = true
				if p.is(j, "<") {
					if c := p.typeArgs(j); c >= 0 {
						p.mark(j, c)
						j = c
					}
				}
			}
		case p.is(j, "("):
			j = p.end(j)
		}
		j++
	}
	if j >= len(p.t) {
		return
	}
	if name != "" {
		from := p.stmtStart(i)
		d := p.define("class", name, "", from, p.end(j))
		for _, a := range p.classDecorators(i) {
			p.sites.decos = append(p.sites.decos, siteAt{a, d})
		}
		p.add(p.block(from), name, Binding{Kind: Defined, Def: d})
		if base != "" {
			p.f.Extends[name] = Binding{Kind: Unbound, Name: base}
			if through != "" {
				base = through + "." + base
			}
			p.pend = append(p.pend, pending{at: i, ref: -1, name: base, recvName: name})
		}
	}
	if p.typed {
		if lt >= 0 {
			if c := p.typeArgs(lt); c >= 0 {
				p.typeParams(lt, c, span{lt, p.end(j)})
			}
		}
		for _, at := range args {
			p.typeList(at+1, p.typeArgs(at))
		}
		if implemented >= 0 {
			p.bases(implemented, name, -1)
		}
	}
	p.skip[j] = true
	p.members(j, name)
}

// decorators is the token after the decorators that start at i. Their names and
// arguments stay uses like any other.
func (p *parser) decorators(i int) int {
	for p.is(i, "@") {
		i += 2
		for p.is(i, ".") {
			i += 2
		}
		if p.is(i, "(") {
			i = p.end(i) + 1
		}
	}
	return i
}

// classDecorators is the token after each "@" before the "class" at i.
func (p *parser) classDecorators(i int) (out []int) {
	for k := i - 1; k > 0; {
		switch {
		case p.is(k, "export") || p.is(k, "default") || p.is(k, "abstract"):
			k--
			continue
		case p.is(k, ")") && p.match[k] > 0:
			k = p.match[k] - 1
		}
		for p.ident(k) && p.is(k-1, ".") {
			k -= 2
		}
		if !p.ident(k) || !p.is(k-1, "@") {
			break
		}
		out = append(out, k)
		k -= 2
	}
	return out
}

var modifiers = map[string]bool{"public": true, "private": true, "protected": true, "static": true, "readonly": true, "abstract": true, "override": true, "async": true, "get": true, "set": true, "declare": true, "accessor": true}

// classBody is the members of one class, in the order written.
type classBody struct {
	class   string
	members []classMember
}

// classMember is the tokens of one member whose start and end were read.
type classMember struct {
	span
	side Side
}

// sideAt is the side of the member of class that holds token i.
func (p *parser) sideAt(i int, class string) Side {
	for s := p.block(i); s.from > 0; s = p.block(s.from) {
		p.spend(1)
		body := p.classBodies[s.from]
		if body == nil {
			continue
		}
		k, at := slices.BinarySearchFunc(body.members, i, func(m classMember, i int) int { return m.from - i })
		if !at {
			k--
		}
		if body.class == class && k >= 0 && i <= body.members[k].to {
			return body.members[k].side
		}
		break
	}
	return AnySide
}

// initEnd is where the initializer from i to end is sure to still be it: a
// string or a number on a line of its own after a value may name the next member.
func (p *parser) initEnd(i, end int) int {
	for j := i + 1; j <= end && j < len(p.t); j++ {
		if p.is(j, "(") || p.is(j, "[") || p.is(j, "{") {
			j = p.end(j)
		} else if t := p.t[j]; t.nl && t.kind != tIdent && t.kind != tPunct && p.canEnd(j-1) {
			return j - 1
		}
	}
	return end
}

func (p *parser) members(open int, class string) {
	close := p.end(open)
	body := &classBody{class: class}
	p.classBodies[open] = body
	for i := open + 1; i < close; i++ {
		at := i
		i = p.decorators(i)
		var names []string
		var ats []int
		for ; at < i; at++ {
			if p.is(at, "@") {
				ats = append(ats, at+1)
				names = append(names, p.t[min(at+1, len(p.t)-1)].text)
			} else if p.is(at, "(") {
				at = p.end(at)
			}
		}
		static := false
		method := func(name string, from, end int) {
			d := p.define("method", name, class, from, end)
			p.f.Defs[d].Static = static
			for _, n := range names {
				p.f.Decorated = append(p.f.Decorated, Decorated{d, n})
			}
			for _, a := range ats {
				p.sites.decos = append(p.sites.decos, siteAt{a, d})
			}
		}
		from := i
		read := func(to int) {
			side := InstanceSide
			if static {
				side = StaticSide
			}
			body.members = append(body.members, classMember{span{from, to}, side})
		}
		for p.ident(i) && modifiers[p.t[i].text] && (p.ident(i+1) || p.is(i+1, "*") || p.is(i+1, "[") || p.is(i+1, "{")) {
			static = static || p.t[i].text == "static"
			p.skip[i] = true
			i++
		}
		if p.is(i, "*") {
			i++
		}
		if p.is(i, "{") { // static block
			if static && p.is(i-1, "static") {
				read(p.end(i))
			}
			i = p.end(i)
			continue
		}
		if !p.ident(i) {
			if p.is(i, "[") {
				if p.ident(i+1) && p.is(i+2, ":") { // an index signature
					p.readType(i+3, p.end(i)-1)
					if c := p.end(i); p.is(c+1, ":") {
						p.readType(c+2, p.typeEnd(c+2)-1)
					}
				}
				i = p.exprEnd(i)
			}
			continue
		}
		name := p.t[i].text
		p.skip[i] = true
		j := i + 1
		for p.is(j, "?") || p.is(j, "!") {
			j++
		}
		if p.is(j, "(") || p.is(j, "<") {
			end, body := p.head(j, j, class)
			if body {
				method(name, from, end)
				read(end)
			}
			i = max(end, i)
			continue
		}
		typ := ""
		if p.is(j, ":") {
			typ = p.typeName(j + 1)
			j = p.skipType(j + 1)
		}
		if p.is(j, "=") {
			end := p.exprEnd(j + 1)
			read(p.initEnd(j+1, end))
			if p.fnValue(j+1, end) {
				method(name, from, end)
			} else if p.is(j+1, "new") && typ == "" {
				typ = p.typeName(j + 2)
			}
			p.fields = append(p.fields, field{class, name, typ})
			if p.sites.wanted != nil {
				p.sites.finits[[2]string{class, name}] = j + 1
			}
			if p.obj.inits == nil {
				p.obj.inits = map[[2]string]int{}
			}
			p.obj.inits[[2]string{class, name}] = j + 1
			p.obj.order = append(p.obj.order, fieldInit{[2]string{class, name}, j + 1})
			i = end
			continue
		}
		p.fields = append(p.fields, field{class, name, typ})
		i = j - 1
	}
}

// wrappers return the function they are given, so what they wrap is what the
// declared name calls.
var wrappers = map[string]bool{"memo": true, "forwardRef": true, "useCallback": true, "debounce": true, "throttle": true, "throttleRAF": true, "observer": true, "withBatchedUpdates": true, "fn": true, "fnUntraced": true}

// fnValue reports whether the expression from i to end is a function.
func (p *parser) fnValue(i, end int) bool {
	if p.is(i, "async") {
		i++
	}
	if p.is(i, "<") {
		if c := p.typeArgs(i); c >= 0 {
			i = c + 1
		}
	}
	switch {
	case p.is(i, "function"):
		return true
	case p.ident(i) && p.is(i+1, "=>"):
		return true
	case p.is(i, "("):
		j := p.end(i) + 1
		if p.is(j, ":") {
			j = p.typeEnd(j + 1)
		}
		if p.is(j, "=>") {
			return true
		}
		return p.fnValue(i+1, p.end(i)-1)
	}
	for p.ident(i) && p.is(i+1, ".") {
		i += 2
	}
	if !p.ident(i) || !wrappers[p.t[i].text] {
		return false
	}
	j := i + 1
	if p.is(j, "<") {
		if c := p.typeArgs(j); c >= 0 {
			j = c + 1
		}
	}
	if !p.is(j, "(") || j >= end {
		return false
	}
	// Effect.fn("name")(function* …): the function is in the second call.
	if c := p.end(j); p.is(c+1, "(") && p.t[i].text == "fn" {
		j = c + 1
	}
	return p.fnValue(j+1, p.end(j)-1)
}

// then reads ".then(m => …)" after the "import(x)" at i: the first token of the
// arrow's parameters and the first of its body, or -1.
func (p *parser) then(i int) (from, body int) {
	if !p.is(i+1, "(") || i+2 >= len(p.t) || p.t[i+2].kind != tString || !p.is(i+3, ")") ||
		!p.is(i+4, ".") || !p.is(i+5, "then") || !p.is(i+6, "(") {
		return -1, -1
	}
	j := i + 7
	if p.is(j, "async") {
		j++
	}
	switch {
	case p.ident(j) && p.is(j+1, "=>"):
		return j, j + 2
	case p.is(j, "(") && p.is(p.end(j)+1, "=>"):
		return j, p.end(j) + 2
	}
	return -1, -1
}

// picked is the export that "lazy(() => import(x))", with or without a ".then",
// loads, "" when the arrow of the ".then" does not say.
func (p *parser) picked(i int) string {
	if !p.is(i+4, ".") || !p.is(i+5, "then") {
		return "default"
	}
	from, body := p.then(i)
	if from >= 0 && p.is(from, "(") {
		from++
	}
	if from < 0 || !p.ident(from) {
		return ""
	}
	m := p.t[from].text
	if p.is(body, "(") && p.is(body+1, "{") && p.is(body+2, "default") && p.is(body+3, ":") {
		body += 4
	}
	switch {
	case p.is(body, m) && p.is(body+1, ".") && p.ident(body+2) && (p.is(body+3, ")") || p.is(body+3, "}")):
		return p.t[body+2].text
	case p.is(body, m) && p.is(body+1, ")"):
		return "default"
	}
	return ""
}

// source is the module an expression from i yields: require("x"), import("x")
// or lazy(() => import("x")).
func (p *parser) source(i, end int) (spec, name string, ok bool) {
	if p.is(i, "await") {
		i++
	}
	name = "*"
	if p.is(i, "React") && p.is(i+1, ".") {
		i += 2
	}
	if p.is(i, "lazy") || p.is(i, "dynamic") {
		name = "default"
		for i < end && !p.is(i, "import") {
			i++
		}
	}
	if (p.is(i, "require") || p.is(i, "import")) && p.is(i+1, "(") && i+2 < len(p.t) && p.t[i+2].kind == tString && p.is(i+3, ")") {
		if name == "*" && i+3 < end {
			if p.is(i+4, ".") && p.ident(i+5) && i+5 == end {
				return p.t[i+2].text, p.t[i+5].text, true
			}
			return "", "", false
		}
		if name == "default" {
			name = p.picked(i)
		}
		return p.t[i+2].text, name, name != ""
	}
	return "", "", false
}

// factory is the kind of the definition a call makes of the module name it is
// bound to, "" for every other value: the few calls of libraries whose result is
// what the rest of a project uses by that name. Every other call stays a value,
// or the index would hold an element for every constant.
func (p *parser) factory(start, end int) string {
	at := start
	for p.ident(at) && p.is(at+1, ".") {
		at += 2
	}
	if !p.ident(at) {
		return ""
	}
	open := at + 1
	if p.is(open, "<") {
		if close := p.typeArgs(open); close > 0 {
			open = close + 1
		}
	}
	if !p.is(open, "(") {
		return ""
	}
	last := p.end(open)
	if p.is(last+1, "(") { // "create<State>()(…)"
		last = p.end(last + 1)
	}
	if last != end {
		return ""
	}
	switch callee := p.t[at].text; {
	case callee == "createTRPCRouter" || callee == "router" && p.is(open+1, "{"):
		return "constant"
	case at != start:
	case callee == "defineStore" || callee == "createAsyncThunk":
		return "function"
	case callee == "create" || callee == "createStore":
		if b := p.scopes[p.module()][callee]; b.Kind == Imported && strings.HasPrefix(b.Spec, "zustand") {
			return "function"
		}
	}
	return ""
}

func (p *parser) variables(i int) {
	exported := p.is(i-1, "export") && i >= p.nsEnd
	from := p.stmtStart(i)
	scope := p.block(i)
	// A "var" of a module stays one of its variables when a block is around it.
	top := scope == p.module()
	if p.is(i, "var") {
		scope = p.varScope(i)
	} else if loop, ok := p.loop(i); ok {
		scope = loop
	}
	p.skip[i] = true
	for j := i + 1; j < len(p.t); {
		var name string
		pattern, nameAt := -1, j
		switch {
		case p.is(j, "{"), p.is(j, "["):
			pattern, j = j, p.end(j)+1
		case p.ident(j):
			name = p.t[j].text
			p.skip[j] = true
			j++
		default:
			return
		}
		if p.is(j, "!") {
			j++
		}
		typ, annotated := "", -1
		if p.is(j, ":") {
			typ, annotated = p.typeName(j+1), j+1
			j = p.skipType(j + 1)
		}
		start, end := j, j-1
		var value *Binding
		made := 0
		if p.is(j, "=") {
			start = j + 1
			end = p.exprEnd(start)
			if p.sites.wanted != nil && name != "" && (p.is(start, "new") || p.ident(start) && p.is(end, ")")) {
				p.sites.inits[initKey{scope, name}] = start
			}
			switch spec, imported, ok := p.source(start, end); {
			case ok:
				value = &Binding{Kind: Imported, Spec: spec, Name: imported}
				p.interest(spec)
			case name == "": // a pattern
				made = p.madeBy(start, end)
			case p.fnValue(start, end):
				d := p.define("function", name, "", from, end)
				value = &Binding{Kind: Defined, Def: d}
			case top && p.factory(start, end) != "":
				d := p.define(p.factory(start, end), name, "", from, end)
				value = &Binding{Kind: Defined, Def: d}
			case p.is(start, "{") && p.hasMethods(start):
				d := p.define("constant", name, "", from, end)
				value = &Binding{Kind: Defined, Def: d}
				first := len(p.f.Defs)
				p.object(start, name)
				all, written := p.writtenOf(p.declaredIn(i, scope), name, nameAt)
				written = append(written, p.selfWritten(start)...)
				for k := first; k < len(p.f.Defs); k++ {
					d := &p.f.Defs[k]
					d.Replaced = d.Replaced || d.Owner == name && (all || slices.Contains(written, d.Name))
				}
			case p.is(start, "new"):
				typ = p.typeName(start + 1)
				p.created[name] = true
				// Under another annotation, or given an instance of another class
				// later, it is neither: the compiler and the run name different ones.
				if annotated >= 0 && p.typeName(annotated) != typ || p.t[i].text != "const" && p.rebuilt(scope, name, typ, nameAt) {
					typ = ""
				}
			case p.is(start, "this") && (end == start || p.is(start+1, "as") || p.is(start+1, "satisfies") || p.is(start+1, "!")):
				// Another name of this; one that is given a second value is not.
				if p.t[i].text == "const" || !p.reassigned(scope, name, j-1) {
					typ = "this"
				}
			default:
				if value, _ = p.alias(start, end); value == nil {
					made = p.madeBy(start, end)
				}
			}
			// A name that is given a second value is not the first one, and a
			// member of it that is given another is not that of the value.
			if made > 0 && name != "" {
				if all, written := p.writtenOf(p.declaredIn(i, scope), name, nameAt); all {
					made = 0
				} else {
					p.f.Exprs[made-1].Written = written
				}
			}
		}
		if pattern < 0 && value == nil && p.t[i].text == "const" && scope == p.module() {
			note(&p.instances, name, p.surely(annotated, start, end))
		}
		if pattern >= 0 {
			p.pattern(pattern, scope, value, made)
		} else {
			b := Binding{Kind: Local, Type: typ, Made: int32(made)}
			if value != nil {
				b = *value
			}
			if p.t[i].text == "var" {
				b = p.redeclared(scope, name, b)
				// In a block, a parameter declared again has the new value only
				// where the block runs.
				if block := p.block(i); block != scope {
					if prev, param := p.scopes[p.paramScopes[scope.to]][name]; param && (classTyped(prev) == "" || classTyped(prev) != classTyped(b)) {
						p.add(block, name, b)
						b = Binding{Kind: Local}
					}
				}
			}
			p.add(scope, name, b)
		}
		if value == nil && top && !p.is(i-1, "declare") {
			first := len(p.unheld)
			names := p.declaredUnheld(pattern, name, start, end, p.t[i].text == "const")
			p.constants(first, pattern, name, from, start, end, exported && pattern < 0 && p.t[i].text == "const")
			if exported && pattern >= 0 {
				for _, n := range names {
					p.pend = append(p.pend, pending{at: j - 1, ref: -1, export: n, name: n})
				}
			}
		}
		if exported && name != "" {
			p.pend = append(p.pend, pending{at: j - 1, ref: -1, export: name, name: name})
		}
		from = end + 2
		if !p.is(end+1, ",") {
			return
		}
		j = end + 2
	}
}

// redeclared is what name is after a "var" declares it in s once more, as b:
// when one of the two is an instance and the other is none of the same class, it
// is neither. A function has no member of the instance, so it may stay.
func (p *parser) redeclared(s span, name string, b Binding) Binding {
	prev, ok := p.scopes[s][name]
	if !ok || classTyped(prev) == classTyped(b) {
		return b
	}
	for _, v := range []Binding{b, prev} {
		if v.Kind == Defined && p.f.Defs[v.Def].Kind == "function" {
			return v
		}
	}
	return Binding{Kind: Local}
}

// classTyped is the type of the variable b, "" when it has none.
func classTyped(b Binding) string {
	if b.Kind != Local {
		return ""
	}
	return b.Type
}

// varScope is the block that a "var" at i belongs to: a statement block holds
// none.
func (p *parser) varScope(i int) span {
	s := p.block(i)
	for s.from > 0 && p.statementBlock(s.from) {
		s = p.block(s.from)
	}
	return s
}

// statementBlock reports that the "{" at open is known to be a plain statement
// block. Any other brace ends the hoisting, as a function body does: that of a
// method named by a string or a computed key is one that no list of bodies holds.
func (p *parser) statementBlock(open int) bool {
	k := open - 1
	switch {
	case k < 0 || p.funcBodies[open]:
		return false
	case p.is(k, "else") || p.is(k, "do") || p.is(k, "try") || p.is(k, "finally"):
		return true
	case p.is(k, "catch"):
		return p.catches(k)
	case p.is(k, ")") && p.match[k] > 0:
		w := p.match[k] - 1
		if p.is(w, "await") {
			w--
		}
		switch {
		case p.is(w-1, "."): // a member call
		case p.is(w, "if") || p.is(w, "for") || p.is(w, "while") || p.is(w, "switch") || p.is(w, "with"):
			return true
		case p.is(w, "catch"):
			return p.catches(w)
		}
	}
	return p.holdsStatements(p.block(open)) && p.startsStatement(open)
}

// catches reports that the "catch" at i is that of a "try", and no method.
func (p *parser) catches(i int) bool {
	return p.is(i-1, "}") && p.match[i-1] > 0 && p.is(p.match[i-1]-1, "try")
}

// holdsStatements reports that s is known to hold statements: an object and a
// class body hold members, and a "{" after one of their names is no block.
func (p *parser) holdsStatements(s span) bool {
	return s.from <= 0 || p.funcBodies[s.from] || p.namespaces[s.from] || p.statementBlock(s.from)
}

// startsStatement reports that the "{" at open, among statements, begins one:
// after another statement, a case or a label.
func (p *parser) startsStatement(open int) bool {
	k := open - 1
	switch {
	case p.is(k, ";") || p.is(k, "{"):
		return true
	case p.is(k, "}"):
		// Not the "}" of a return type written as an object.
		o := p.match[k]
		return o > 0 && (p.funcBodies[o] || !p.is(o-1, ":") && p.statementBlock(o))
	case p.is(k, ")") && p.t[open].nl && p.match[k] > 0:
		// "o.go()" and a block on the next line.
		w := p.match[k] - 1
		if !p.ident(w) {
			return false
		}
		for p.is(w-1, ".") && p.ident(w-2) {
			w -= 2
		}
		return !p.is(w-1, "extends") && (p.t[w].nl || p.is(w-1, ";") || p.is(w-1, "{") || p.is(w-1, "}"))
	case p.is(k, ":"):
		label := k - 1
		if p.is(label, "default") || p.ident(label) && (p.is(label-1, ";") || p.is(label-1, "{") || p.is(label-1, "}") || p.is(label-1, ")") || p.t[label].nl && p.canEnd(label-1)) {
			return true
		}
		for j := label; j >= 0 && !p.is(j, ";") && !p.is(j, "{") && !p.is(j, "}"); j-- {
			switch {
			case p.is(j, "case"):
				return true
			case (p.is(j, ")") || p.is(j, "]")) && p.match[j] >= 0:
				j = p.match[j]
			}
		}
	}
	return false
}

// declaredIn is where a write can reach what the keyword at i declares in scope:
// a "var" lives beyond its block.
func (p *parser) declaredIn(i int, scope span) span {
	if p.t[i].text == "var" {
		return p.module()
	}
	return scope
}

// reassigned reports that name is given a value in s by another token than decl.
func (p *parser) reassigned(s span, name string, decl int) bool {
	for k := s.from; k <= s.to && k < len(p.t); k++ {
		if k != decl && p.is(k, name) && p.is(k+1, "=") && !p.is(k-1, ".") && !p.is(k-1, "?.") {
			return true
		}
	}
	return false
}

// self reports that the token at i is this, or a name that is bound to it.
func (p *parser) self(i int) bool {
	if p.is(i, "this") {
		return true
	}
	if !p.ident(i) || p.is(i-1, ".") || p.is(i-1, "?.") {
		return false
	}
	b, ok := p.visible(i, p.t[i].text)
	return ok && b.Kind == Local && b.Type == "this"
}

// loop is the span of the "for" whose head declares at i: its variables end with
// its body.
func (p *parser) loop(i int) (span, bool) {
	if !p.is(i-1, "(") || !p.is(i-2, "for") && !(p.is(i-2, "await") && p.is(i-3, "for")) {
		return span{}, false
	}
	body := p.end(i-1) + 1
	if p.is(body, "{") {
		return span{i - 1, p.end(body)}, true
	}
	return span{i - 1, p.exprEnd(body)}, true
}

// store records that the value from i to end is put under the property name,
// when it ends in a name: "getUser", "a.save", "memo(View)", "this.go.bind(this)".
func (p *parser) store(i, end int, name string) {
	if p.is(end, ")") && end < len(p.t) && p.match[end] >= 2 && p.is(p.match[end]-1, "bind") && p.is(p.match[end]-2, ".") {
		end = p.match[end] - 3
	}
	if b, at := p.alias(i, end); b != nil {
		p.under[at] = name
	} else if p.ident(end) {
		p.under[end] = name
	}
}

// storedByName reads "defineProperty(o, 'name', { value: fn })" and
// "set(o, 'name', fn)", whose parenthesis is at open: fn is stored as name.
func (p *parser) storedByName(open int) {
	a := p.argSpans(open)
	if len(a) < 3 || p.t[a[1].from].kind != tString {
		return
	}
	name, value := p.t[a[1].from].text, a[2]
	if p.is(open-1, "set") {
		p.store(value.from, value.to, name)
		return
	}
	if p.is(value.from, "{") {
		p.properties(value.from, func(_, key, after, end int) {
			if p.is(key, "value") && p.is(after, ":") {
				p.store(after+1, end, name)
			}
		})
	}
}

// alias is the binding of "const a = memo(b)", the same value under a new name,
// and the token that names b.
func (p *parser) alias(i, end int) (*Binding, int) {
	if p.is(i, "React") && p.is(i+1, ".") {
		i += 2
	}
	// "Object.assign(Root, parts)" is Root.
	if p.is(i, "Object") && p.is(i+1, ".") && p.is(i+2, "assign") && p.is(i+3, "(") && p.ident(i+4) && p.is(i+5, ",") {
		return &Binding{Kind: Unbound, Name: p.t[i+4].text}, i + 4
	}
	// Effect.fn takes a name or a schema first, not the function it returns.
	if p.ident(i) && wrappers[p.t[i].text] && !strings.HasPrefix(p.t[i].text, "fn") &&
		p.is(i+1, "(") && p.ident(i+2) && (p.is(i+3, ")") || p.is(i+3, ",")) {
		return &Binding{Kind: Unbound, Name: p.t[i+2].text}, i + 2
	}
	return nil, -1
}

// wrappedName is the token of the name that the call ending at end is given,
// "f(Name)", "f(a)(Name, b)" or "f(g(Name))", or -1.
func (p *parser) wrappedName(end int) int {
	for n := 0; n < 4 && p.is(end, ")") && p.match[end] >= 0; n++ {
		j := p.match[end] + 1
		if p.ident(j) && (p.is(j+1, ")") || p.is(j+1, ",")) {
			return j
		}
		for p.is(j+1, ".") {
			j += 2
		}
		if !p.is(j+1, "(") {
			break
		}
		end = p.end(j + 1)
		for p.is(end+1, "(") {
			end = p.end(end + 1)
		}
	}
	return -1
}

// objectStart reports whether the "{" at i opens an object literal.
func (p *parser) objectStart(i int) bool {
	if i == 0 {
		return false
	}
	t := p.t[i-1]
	if t.kind == tIdent {
		return t.text == "return" || t.text == "default" || t.text == "yield" || t.text == "await"
	}
	switch t.text {
	case "=", "(", "[", ",", "?", "||", "&&", "??", "...":
		return true
	case ":":
		return p.entries(i)
	}
	return false
}

// entries reports that the braces at open, which follow a ":", start like an
// object and not like the statements of a case or a label.
func (p *parser) entries(open int) bool {
	i := open + 1
	if i >= len(p.t) || p.is(i, "}") || p.is(i, "...") || p.is(i, "[") || p.is(i, "*") {
		return true
	}
	if p.t[i].kind == tPunct {
		return false
	}
	if p.is(i+1, ":") || p.is(i+1, ",") || p.is(i+1, "}") {
		return true
	}
	switch p.t[i].text {
	case "if", "for", "while", "switch", "with":
		return false
	case "async", "get", "set":
		if p.ident(i+1) || p.is(i+1, "*") || p.is(i+1, "[") {
			return true
		}
	}
	j := i + 1
	if p.is(j, "<") {
		if c := p.typeArgs(j); c >= 0 {
			j = c + 1
		}
	}
	if !p.is(j, "(") {
		return false
	}
	after := p.end(j) + 1
	return p.is(after, "{") || p.is(after, ":")
}

// property is one entry of an object literal: its name token, the token after
// the name, and its last token.
func (p *parser) properties(open int, visit func(from, name, after, end int)) {
	close := p.end(open)
	for i := open + 1; i < close; i++ {
		from := i
		for (p.is(i, "async") || p.is(i, "get") || p.is(i, "set")) && !p.is(i+1, ":") && !p.is(i+1, "(") && !p.is(i+1, ",") && !p.is(i+1, "}") {
			p.skip[i] = true
			i++
		}
		if p.is(i, "*") {
			i++
		}
		name := i
		if p.is(i, "[") {
			i = p.end(i)
		}
		after := i + 1
		end := i
		for end+1 < close && !p.is(end+1, ",") {
			end++
			switch {
			case p.is(end, "(") || p.is(end, "[") || p.is(end, "{"):
				end = p.end(end)
			case p.is(end, "<"):
				if c := p.typeArgs(end); c >= 0 {
					end = c
				}
			}
		}
		visit(from, name, after, end)
		i = end + 1
	}
}

func (p *parser) hasMethods(open int) bool {
	found := false
	p.properties(open, func(_, name, after, end int) {
		found = found || p.ident(name) && (p.is(after, "(") || p.is(after, "<") || p.is(after, ":") && p.fnValue(after+1, end))
	})
	return found
}

// object reads an object literal: keys are no uses, and the functions of a named
// one are its methods.
func (p *parser) object(open int, owner string) {
	p.skip[open] = true
	first := len(p.f.Defs)
	p.properties(open, func(from, name, after, end int) {
		if name >= len(p.t) || p.t[name].kind == tPunct {
			// A spread or a computed key may replace any member before it.
			if p.is(name, "...") || p.is(name, "[") {
				for d := first; d < len(p.f.Defs); d++ {
					p.f.Defs[d].Replaced = p.f.Defs[d].Replaced || p.f.Defs[d].Owner == owner
				}
			}
			return
		}
		switch {
		case after > end: // { name }
			p.store(name, name, p.t[name].text)
		case p.is(after, ":"):
			p.store(after+1, end, p.t[name].text)
		}
		switch {
		case p.is(after, "(") || p.is(after, "<"):
			p.skip[name] = true
			if last, body := p.head(after, after, ""); body && owner != "" {
				p.define("method", p.t[name].text, owner, from, last)
			}
		case p.is(after, ":"):
			p.skip[name] = true
			if owner != "" && p.fnValue(after+1, end) {
				p.define("method", p.t[name].text, owner, from, end)
			}
		}
	})
}

func (p *parser) importDecl(i int) {
	j := i + 1
	typeOnly := p.is(j, "type") && !p.is(j+1, "from") && !p.is(j+1, ",")
	if typeOnly {
		j++
	}
	type name struct{ local, imported string }
	var names []name
	for ; j < len(p.t) && p.t[j].kind != tString; j++ {
		switch {
		case p.is(j, "{"):
			for k := j + 1; k < p.end(j); k++ {
				if p.is(k, "type") && p.ident(k+1) && !p.is(k+1, "as") {
					k++
				}
				if !p.ident(k) && p.t[k].kind != tString {
					continue
				}
				n := name{p.t[k].text, p.t[k].text}
				if p.is(k+1, "as") && k+2 < len(p.t) {
					k += 2
					n.local = p.t[k].text
				}
				names = append(names, n)
			}
			j = p.end(j)
		case p.is(j, "*") && p.is(j+1, "as"):
			names = append(names, name{p.t[min(j+2, len(p.t)-1)].text, "*"})
			j += 2
		case p.is(j, "="): // import x = require("y"), or = A.B
			if p.ident(j-1) && !p.is(j+1, "require") {
				// The alias cannot be followed: its uses are uses of the member
				// it names, which the alias uses too.
				p.vagueType(p.block(i), p.t[j-1].text)
				p.add(p.block(i), p.t[j-1].text, Binding{Kind: Loose, Name: p.t[p.chainEnd(j+1)].text})
				p.readType(j+1, j+1)
			}
			if p.ident(j-1) && p.is(j+1, "require") && j+3 < len(p.t) {
				names = append(names, name{p.t[j-1].text, "*"})
				j += 3
				p.mark(i, j+1)
				p.add(p.block(i), names[len(names)-1].local, Binding{Kind: Imported, Spec: p.t[j].text, Name: "*"})
				p.f.Module = p.f.Module || p.block(i) == p.module()
			}
			return
		case p.is(j, ";"), p.is(j, "("):
			return
		// "import from from './x'" binds a default import named "from".
		case p.ident(j) && (!p.is(j, "from") || j+1 < len(p.t) && p.t[j+1].kind != tString):
			names = append(names, name{p.t[j].text, "default"})
		}
	}
	if j >= len(p.t) {
		return
	}
	p.mark(i, j)
	p.interest(p.t[j].text)
	for _, n := range names {
		p.add(p.block(i), n.local, Binding{Kind: Imported, Spec: p.t[j].text, Name: n.imported})
	}
}

func (p *parser) exportDecl(i int) {
	j := i + 1
	if p.is(j, "type") && (p.is(j+1, "{") || p.is(j+1, "*")) {
		j++
	}
	switch {
	case p.is(j, "{"):
		c := p.end(j)
		from := ""
		if p.is(c+1, "from") && c+2 < len(p.t) {
			from = p.t[c+2].text
			p.mark(i, c+2)
		} else {
			p.mark(i, c)
		}
		for k := j + 1; k < c; k++ {
			if p.is(k, "type") && p.ident(k+1) && !p.is(k+1, "as") {
				k++
			}
			if p.is(k, ",") {
				continue
			}
			local, exported := p.t[k].text, p.t[k].text
			if p.is(k+1, "as") && k+2 < len(p.t) {
				k += 2
				exported = p.t[k].text
			}
			if from != "" {
				p.f.Exports[exported] = Binding{Kind: Imported, Spec: from, Name: local}
			} else {
				p.pend = append(p.pend, pending{at: k, ref: -1, export: exported, name: local})
			}
		}
	case p.is(j, "*"):
		if p.is(j+1, "as") && p.is(j+3, "from") && j+4 < len(p.t) {
			p.f.Exports[p.t[j+2].text] = Binding{Kind: Imported, Spec: p.t[j+4].text, Name: "*"}
			p.mark(i, j+4)
		} else if p.is(j+1, "from") && j+2 < len(p.t) {
			p.f.Stars = append(p.f.Stars, p.t[j+2].text)
			p.mark(i, j+2)
		}
	case p.is(j, "default"), p.is(j, "="):
		p.skip[j] = true
		k := j + 1
		as := "default"
		if p.is(j, "=") {
			as = "="
		}
		p.exportValue(k, as)
	default:
		for p.is(j, "async") || p.is(j, "abstract") || p.is(j, "declare") || p.is(j, "const") && p.is(j+1, "enum") {
			j++
		}
		if p.is(j, "function") || p.is(j, "class") || p.typed && (p.is(j, "interface") || p.is(j, "type") || p.is(j, "enum")) {
			k := j + 1
			if p.is(k, "*") {
				k++
			}
			if p.ident(k) {
				p.pend = append(p.pend, pending{at: k, ref: -1, export: p.t[k].text, name: p.t[k].text})
			}
		}
	}
}

// exportValue records "export default X" and "module.exports = X".
func (p *parser) exportValue(k int, as string) {
	if p.f.Exports[as].Kind == Defined {
		return // commonJS defined it
	}
	for p.is(k, "async") || p.is(k, "abstract") {
		k++
	}
	switch {
	case p.typed && p.is(k, "interface") && p.ident(k+1):
		p.pend = append(p.pend, pending{at: k + 1, ref: -1, export: as, name: p.t[k+1].text})
	case p.is(k, "function") || p.is(k, "class"):
		n := k + 1
		if p.is(n, "*") {
			n++
		}
		if p.ident(n) && !p.is(n, "extends") {
			p.pend = append(p.pend, pending{at: n, ref: -1, export: as, name: p.t[n].text})
		} else {
			p.unnamed(as, k)
		}
	case p.is(k, "(") || p.is(k, "<"):
		p.unnamed(as, k)
	case p.is(k, "{"):
		p.properties(k, func(_, name, after, end int) {
			if after > end || p.is(after, ":") && after+1 == end {
				p.mark(name, end)
			}
			key := func() { p.f.Stored = append(p.f.Stored, Stored{Name: p.t[name].text, Ref: -1}) }
			if p.ident(name) && (after > end || p.is(after, ":") && after+1 == end && p.ident(end)) {
				key()
			} else if p.ident(name) && p.is(after, ":") {
				if spec, member, ok := p.source(after+1, end); ok {
					p.f.Exports[p.t[name].text] = Binding{Kind: Imported, Spec: spec, Name: member}
					p.mark(name, end)
					key()
				}
			}
			switch {
			case !p.ident(name):
			case after > end:
				p.pend = append(p.pend, pending{at: name, ref: -1, export: p.t[name].text, name: p.t[name].text})
			case p.is(after, ":") && after+1 == end && p.ident(end):
				p.pend = append(p.pend, pending{at: end, ref: -1, export: p.t[name].text, name: p.t[end].text})
			}
		})
	case p.ident(k):
		end := p.exprEnd(k)
		note(&p.newDefaults, as, p.surely(-1, k, end))
		if spec, name, ok := p.source(k, end); ok {
			p.f.Exports[as] = Binding{Kind: Imported, Spec: spec, Name: name}
			p.mark(k, end)
			return
		}
		at, name := k, p.t[k].text
		if a, wrapped := p.alias(k, end); a != nil {
			at, name = wrapped, a.Name
		} else if end != k && !p.is(k+1, "as") && !p.is(k+1, "satisfies") && !p.is(k+1, "!") {
			// The result of a call or of a member, not the name it starts with.
			p.f.Exports[as] = Binding{Kind: Loose}
			p.unheld = append(p.unheld, unheld{export: as, from: k, to: end, constant: true})
			if w := p.wrappedName(end); w >= 0 {
				p.pend = append(p.pend, pending{at: w, ref: handedOver, name: p.t[w].text})
			}
			return
		}
		p.mark(at, at)
		p.pend = append(p.pend, pending{at: at, ref: -1, export: as, name: name})
	}
}

// A reserved word names nothing. A contextual word names a function or a value
// like any other, wherever it is not used as syntax.
var (
	reserved   = words("await break case catch class const continue debugger default delete do else enum export extends false finally for function if implements import in instanceof interface let new null package private protected public return static super switch this throw true try typeof var void while with yield")
	contextual = words("abstract any as asserts async boolean declare from get infer is keyof namespace never number object of override readonly require satisfies set string symbol type undefined unique unknown")
)

func words(list string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.Fields(list) {
		out[w] = true
	}
	return out
}

// syntax reports that the contextual word at i is a modifier, an operator or a
// module load here, and no use of a name.
func (p *parser) syntax(i int) bool {
	sameLine := func(k int) bool { return k >= 0 && k < len(p.t) && !p.t[k].nl }
	// "async function", "get x", "declare const": a word follows on the line.
	if sameLine(i+1) && p.t[i+1].kind != tPunct {
		return true
	}
	// "for (x of [y])": it follows a value on the line.
	if t := i - 1; t >= 0 && sameLine(i) && (p.ident(t) && !reserved[p.t[t].text] || p.is(t, "]")) {
		return true
	}
	switch p.t[i].text {
	case "require":
		return p.is(i+1, "(") && i+2 < len(p.t) && p.t[i+2].kind == tString
	case "async": // async (x) => …
		j := i + 1
		if p.is(j, "<") {
			if c := p.typeArgs(j); c >= 0 {
				j = c + 1
			}
		}
		if p.is(j, "(") {
			after := p.end(j) + 1
			return p.is(after, "=>") || p.is(after, ":")
		}
	}
	return false
}

// ref records a use; its receiver and name are bound once every declaration is
// read.
func (p *parser) ref(r Ref, at int, recvName string) {
	bound(len(p.f.Refs)+1, maxRefs)
	r.Def = p.holder(at)
	if name, ok := p.under[at]; ok {
		p.f.Stored = append(p.f.Stored, Stored{Name: name, Ref: len(p.f.Refs)})
	}
	if h, ok := p.passed[at]; ok && !r.Call {
		// Into is the callee's token until every use is read.
		p.f.Handed = append(p.f.Handed, Handed{Ref: len(p.f.Refs), Into: h.into, Prop: h.prop})
	}
	p.pend = append(p.pend, pending{at: at, ref: len(p.f.Refs), name: r.Name, recvName: recvName})
	p.f.Refs = append(p.f.Refs, r)
}

func (p *parser) enclosing(at int) int {
	// Patterns are read while definitions are still being found.
	if p.defs.at == nil {
		best := -1
		p.spend(len(p.spans))
		for i, s := range p.spans {
			if s.from <= at && at <= s.to && (best < 0 || s.from >= p.spans[best].from) {
				best = i
			}
		}
		return best
	}
	return p.defs.at[at]
}

// class of the definition that holds token i.
func (p *parser) classAt(i int) string {
	// "this" in a function of a returned object is that of the class around the
	// object, and the object itself only where there is none.
	object := ""
	for k := p.enclosing(i); k >= 0; k = p.defs.parent[k] {
		p.spend(1)
		switch d := p.f.Defs[k]; {
		case d.Kind == "class":
			return d.Name
		case d.Returned:
			object = cmp.Or(object, d.Owner)
		case d.Owner != "":
			return d.Owner
		}
	}
	return object
}

func (p *parser) called(i int) bool {
	j := i + 1
	if p.is(j, "?.") || p.is(j, "!") {
		j++
	}
	if p.is(j, "<") {
		if c := p.typeArgs(j); c >= 0 && (p.is(c+1, "(") || p.template(c+1)) {
			return true
		}
	}
	return p.t[i].tag || p.is(j, "(") || p.template(j) || !p.is(j, ".") && p.constructed(i) || p.parenCallee(i+1)
}

// template reports a template literal at i: after a name, the name is its tag.
func (p *parser) template(i int) bool {
	return i < len(p.t) && p.t[i].kind == tString && p.t[i].text == "`"
}

// constructed reports that the chain of names ending at i follows "new".
func (p *parser) constructed(i int) bool {
	for p.is(i-1, ".") && p.ident(i-2) {
		i -= 2
	}
	return p.is(i-1, "new")
}

// parenCallee reports that the parentheses closing after the name before j hold
// what is called: "(a.b as T)(…)", "(a!)(…)".
func (p *parser) parenCallee(j int) bool {
	for {
		switch {
		case p.is(j, "!"):
			j++
			continue
		case p.is(j, "as"), p.is(j, "satisfies"):
			j = p.typeEnd(j + 1)
			continue
		}
		break
	}
	if !p.is(j, ")") || !p.is(j+1, "(") || p.match[j] < 0 {
		return false
	}
	// The "(" must group, not hold the arguments of another call or a condition.
	k := p.match[j] - 1
	if k < 0 {
		return true
	}
	switch p.t[k].text {
	case "(", ";", "{", "}", "=", "!", "new", ",", ":", "?", "||", "&&", "??", "=>", "[", "...", "return", "await", "yield", "void", "typeof", "throw", "case", "else", "do":
		return true
	}
	return false
}

func (p *parser) use(i int) {
	t := p.t[i]
	if t.kind == tString && p.is(i-1, "[") && p.is(i+1, "]") && i >= 2 && (p.ident(i-2) || p.is(i-2, ")") || p.is(i-2, "]")) && !p.skip[i] {
		call := p.is(i+2, "(") || p.is(i+2, "?.") && p.is(i+3, "(")
		p.ref(Ref{Line: int(t.line), Name: t.text, Call: call, RecvKind: Unknown}, i, "")
		if p.is(i+2, "=") { // "api['save'] = fn" is read back as "api.save"
			p.store(i+3, p.exprEnd(i+3), t.text)
		}
		return
	}
	if t.kind != tIdent || p.skip[i] {
		return
	}
	if p.is(i-1, ".") || p.is(i-1, "?.") {
		p.member(i)
		return
	}
	if t.text == "module" && p.is(i+1, ".") && p.is(i+2, "exports") {
		if p.is(i+3, "=") {
			p.exportValue(i+4, "=")
		} else if p.is(i+3, ".") && p.is(i+5, "=") && p.ident(i+4) {
			p.cjsExport(p.t[i+4].text)
			p.f.Stored = append(p.f.Stored, Stored{Name: p.t[i+4].text, Ref: -1})
			p.exportValue(i+6, p.t[i+4].text)
		}
		return
	}
	if t.text == "exports" && p.is(i+1, ".") && p.ident(i+2) && p.is(i+3, "=") {
		p.cjsExport(p.t[i+2].text)
		p.f.Stored = append(p.f.Stored, Stored{Name: p.t[i+2].text, Ref: -1})
		p.exportValue(i+4, p.t[i+2].text)
		return
	}
	// "require('./job')()" calls what the module exports.
	if t.text == "require" && p.is(i+1, "(") && i+2 < len(p.t) && p.t[i+2].kind == tString && p.is(i+3, ")") && p.is(i+4, "(") {
		b := Binding{Kind: Imported, Spec: p.t[i+2].text, Name: "*"}
		p.f.Refs = append(p.f.Refs, Ref{Line: int(t.line), Def: p.holder(i), Name: t.text, Call: true, Bind: b})
		return
	}
	if t.text == "return" && p.is(i+1, "[") {
		p.list(i+1, handed{into: -1})
	}
	// A label is on the line of its "break" or "continue".
	if reserved[t.text] || !t.nl && (p.is(i-1, "break") || p.is(i-1, "continue")) {
		return
	}
	call := p.called(i)
	// Most contextual words read as a value are types; one that is neither
	// called nor declared here is not a use.
	if contextual[t.text] && (p.syntax(i) || !call && !p.declared[t.text]) {
		return
	}
	p.ref(Ref{Line: int(t.line), Name: t.text, Call: call}, i, "")
	p.arguments(i, call)
	if call {
		p.siteAt(i)
	}
}

// hand records that the value from i to end goes to h, when it is a name, a
// member chain or one bound with "bind".
func (p *parser) hand(i, end int, h handed) {
	if p.is(end, ")") && end < len(p.t) && p.match[end] >= 2 && p.is(p.match[end]-1, "bind") && p.is(p.match[end]-2, ".") {
		end = p.match[end] - 3
	}
	for k := i; p.ident(k) && k <= end; k += 2 {
		if k == end {
			p.passed[end] = h
		} else if !p.is(k+1, ".") {
			return
		}
	}
}

// list hands each element of the brackets at open to h.
func (p *parser) list(open int, h handed) {
	from, last := open+1, p.end(open)
	for k := from; k <= last; k++ {
		switch {
		case k == last || p.is(k, ","):
			p.hand(from, k-1, h)
			from = k + 1
		case p.is(k, "(") || p.is(k, "[") || p.is(k, "{"):
			k = p.end(k)
		}
	}
}

// arguments hands the arguments of the call of the name at i to it.
func (p *parser) arguments(i int, call bool) {
	j := i + 1
	if p.is(j, "?.") {
		j++
	}
	if p.is(j, "<") {
		if c := p.typeArgs(j); c >= 0 {
			j = c + 1
		}
	}
	if call && p.is(j, "(") && !p.t[i].tag {
		p.list(j, handed{into: i})
	}
}

func (p *parser) member(i int) {
	t := p.t[i]
	r := Ref{Line: int(t.line), Name: t.text, Call: p.called(i), Write: p.is(i+1, "="), RecvKind: Unknown}
	recv := ""
	o := i - 2
	if p.is(o, "!") {
		o--
	}
	switch {
	case p.self(o) || p.is(o, "super"):
		r.RecvKind, r.Via, r.Super = This, p.classAt(i), p.is(o, "super")
		r.Side = p.sideAt(i, r.Via)
	case p.ident(o) && !p.is(o-1, ".") && !p.is(o-1, "?."):
		r.RecvKind, recv = Named, p.t[o].text
	case p.ident(o) && p.ident(o-2) && !p.self(o-2) && !p.is(o-3, ".") && !p.is(o-3, "?."):
		r.RecvKind, r.Via, recv = Named, p.t[o].text, p.t[o-2].text
	case p.ident(o) && p.self(o-2):
		class := p.classAt(i)
		p.spend(len(p.fields))
		for _, f := range p.fields {
			if f.class == class && f.name == p.t[o].text && f.typ != "" {
				r.RecvKind, recv = Field, f.typ
			}
		}
		// A written type that the file declares nothing for says less than the value.
		if n := p.obj.fields[[2]string{class, p.t[o].text}]; n > 0 {
			if _, typed := p.visible(i, recv); !typed {
				r.RecvKind, recv, r.Bind = Named, "", Binding{Kind: Local, Made: int32(n)}
			}
		}
	case p.is(o, ")") && p.is(o-3, "require") && p.is(o-2, "(") && p.t[o-1].kind == tString:
		r.RecvKind, r.Bind = Named, Binding{Kind: Imported, Spec: p.t[o-1].text, Name: "*"}
	case p.is(o, ")"):
		if k := p.match[o]; k >= 2 && p.is(k-2, "new") && p.ident(k-1) {
			r.RecvKind, recv = Typed, p.t[k-1].text
		} else if n := p.receiverExpr(o); n > 0 {
			r.RecvKind, r.Bind = Named, Binding{Kind: Local, Made: int32(n)}
		}
	}
	p.ref(r, i, recv)
	p.arguments(i, r.Call)
	if (t.text == "defineProperty" || t.text == "set") && (p.is(i-2, "Object") || p.is(i-2, "Reflect")) && p.is(i+1, "(") {
		p.storedByName(i + 1)
	}
	// Fastify: "app.decorate('name', fn)" is read back as "app.name".
	if strings.HasPrefix(t.text, "decorate") && p.is(i+1, "(") && i+3 < len(p.t) && p.t[i+2].kind == tString && p.is(i+3, ",") {
		p.store(i+4, p.exprEnd(i+4), p.t[i+2].text)
	}
	if r.Call {
		p.siteAt(i)
	}
	if r.Write && r.RecvKind == This && p.sites.wanted != nil {
		p.sites.finits[[2]string{r.Via, t.text}] = i + 2
	}
	if r.Write { // "Card.Header = CardHeader"
		p.store(i+2, p.exprEnd(i+2), t.text)
	}
}

// visible is the binding of name in the smallest scope around token at.
func (p *parser) visible(at int, name string) (Binding, bool) {
	for k := p.nest.at[at]; k >= 0; k = p.nest.parent[k] {
		p.spend(1)
		if b, ok := p.scopes[p.nest.spans[k]][name]; ok {
			return b, true
		}
	}
	return Binding{}, false
}

func (p *parser) lookup(at int, name string) Binding {
	found, ok := p.visible(at, name)
	// "const a = memo(b)": follow the alias.
	for n := 0; ok && found.Kind == Unbound && found.Name != "" && found.Name != name && n < 4; n++ {
		name = found.Name
		found, ok = p.visible(at, name)
	}
	return found
}

func (p *parser) bind() {
	p.markBuilt() // before the uses take their bindings
	p.linkTwins()
	slices.SortStableFunc(p.pend, func(a, b pending) int { return a.at - b.at })
	for _, q := range p.pend {
		switch {
		case q.ref >= 0:
			r := &p.f.Refs[q.ref]
			look := p.lookup
			if r.Type {
				look = p.lookupType
			}
			if r.RecvKind == Bare {
				r.Bind = look(q.at, q.name)
			} else if q.recvName != "" {
				r.Bind = look(q.at, q.recvName)
				if r.RecvKind == Field || r.RecvKind == Typed {
					r.Bind.Type = q.recvName
				}
				if r.RecvKind == Named {
					r.Rewritten = p.rewrittenMember(q.at, q.recvName, cmp.Or(r.Via, r.Name))
				}
				if r.Bind.Type != "" {
					t := p.lookup(q.at, r.Bind.Type)
					t.Type = r.Bind.Type
					r.Bind = t
				}
			}
		case q.export != "":
			at := min(q.at, len(p.t)-1)
			b := p.lookup(at, q.name)
			if b.Kind == Local {
				b = p.scopes[p.module()][q.name]
			}
			// A name that is a type, and no value, is exported as that alone.
			t, typed := p.scopes[p.module()][typeKey(q.name)]
			typed = typed && t.Kind != Unbound // a namespace is exported as a value
			if typed && !(b.Kind == Defined && p.f.Defs[b.Def].Kind == "class") {
				if p.f.Types == nil {
					p.f.Types = map[string]Binding{}
				}
				p.f.Types[q.export] = t
			}
			if !typed || b != (Binding{}) {
				p.f.Exports[q.export] = b
				// One whose member is written here is no sure instance anywhere.
				if c := p.instances[q.name]; c != "" && b.Kind == Local && !p.membersWritten(p.module(), q.name).any() {
					p.instance(q.export, c)
				}
				p.exportedValue(q.export, q.name)
			}
		case q.ref == handedOver:
			// An unknown wrapper may run it for whoever imports the result, under
			// any name: no answer over this file is complete. It wraps a function
			// or class of this file, or the one name that it is given.
			b := p.lookup(q.at, q.name)
			if b.Kind == Defined && p.f.Defs[b.Def].Kind != "constant" || b.Kind == Imported && p.is(q.at+1, ")") {
				p.f.Incomplete = true
			}
		default: // base class
			name, member, dotted := strings.Cut(q.name, ".")
			b := p.lookup(q.at, name)
			if dotted {
				// Only a namespace import says which module has the member.
				if b.Kind == Imported && b.Name == "*" {
					b.Name = member
				} else {
					b = Binding{Kind: Loose, Name: member}
				}
			}
			p.f.Extends[q.recvName] = b
			if dotted {
				p.serviceTag(q, name, member)
			}
		}
	}
	for as, c := range p.newDefaults {
		p.instance(as, c)
	}
	// An assigned property may be set again, to anything.
	for as := range p.cjsNames {
		delete(p.f.Instances, as)
	}
	p.bindBases()
	p.settle()
	p.handedOn()
}

// instance records that the export as is one of the class that the module names
// class; a name it declares nothing for is a global, and no class of a project.
func (p *parser) instance(as, c string) {
	b := p.scopes[p.module()][c]
	if b.Kind != Defined && b.Kind != Imported {
		return
	}
	if p.f.Instances == nil {
		p.f.Instances = map[string]Binding{}
	}
	p.f.Instances[as] = b
}

// handedOn turns the callee tokens of f.Handed into uses, and drops the values
// that are a global or a name nothing declares.
func (p *parser) handedOn() {
	kept := p.f.Handed[:0]
	for _, h := range p.f.Handed {
		if r := &p.f.Refs[h.Ref]; r.RecvKind == Bare && r.Bind.Kind == Unbound {
			continue
		}
		if h.Into >= 0 {
			// pend is in token order.
			i, _ := slices.BinarySearchFunc(p.pend, h.Into, func(q pending, at int) int { return q.at - at })
			callee := -1
			for ; i < len(p.pend) && p.pend[i].at == h.Into; i++ {
				if q := p.pend[i]; q.ref >= 0 && p.f.Refs[q.ref].Call {
					callee = q.ref
				}
			}
			if callee < 0 {
				continue
			}
			h.Into = callee
		}
		kept = append(kept, h)
	}
	p.f.Handed = slices.Clip(kept)
}
