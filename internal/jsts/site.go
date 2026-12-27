package jsts

// Sites are the calls and decorators that may register a handler with a
// framework, recorded as written. This package knows no framework: the caller
// says by Want which member names are of interest for an import, and proves what
// a Chain is from the bindings it carries.

import (
	"slices"
	"strings"
)

// Want names the members to record in a file that imports spec: a member name
// for calls of it, "new" for constructor calls, "@" for decorators. Want("") is
// recorded in every file, and then only for a call whose first argument is a
// string starting with "/".
type Want func(spec string) []string

// Site is a call or a decorator that may register a handler.
type Site struct {
	Def       int // decorator: the decorated definition; call: the innermost one, -1
	Decorator bool
	Chain     *Chain
	Seg       int // the registering call, Chain.Segs[Seg]; -1: a bare decorator or call of Chain.Name
}

// Chain is an expression "root.a(…).b(…)".
type Chain struct {
	Name   string   // the first name as written; "this.x" for a field
	Root   Binding  // what Name is
	Module bool     // Name is declared at module level
	Scope  int      // tells apart the declarations of one name; -1: none here
	New    bool     // "new Name(…)"
	Made   *Chain   // a variable or field: the expression that gave it its value
	Type   *Binding // an annotated parameter or field: what the type name is
	Segs   []Seg
}

// Seg is one step of a chain: a member, a call of it, or a call of what stands
// before (Name "").
type Seg struct {
	Name      string
	Call      bool
	Args      []Arg
	Line, End int
	From, To  int32 // the first and the last token of the step
}

type ArgKind uint8

const (
	ArgOther ArgKind = iota
	ArgString
	ArgNumber
	ArgName // a name or member chain
	ArgObject
	ArgArray
	ArgFunc     // an inline function, also one wrapped by a call
	ArgCall     // a call that wraps no function; Bind is what its first name is
	ArgTemplate // a template with substitutions; Items are its pieces in order
)

// Arg is one argument, or a value inside one.
type Arg struct {
	Kind   ArgKind
	Text   string  // the string, or the expression as written
	Bind   Binding // ArgName: what its first name is
	Module bool    // ArgName: the first name is declared at module level
	Scope  int     // ArgName: as Chain.Scope
	First  string  // ArgFunc: the first parameter; ArgCall: the member names in it; ArgName of a parameter: its members
	Lazy   string  // ArgFunc: the module that "() => import(…)" imports
	Ref    int     // ArgName: the use of its last name in File.Refs, -1
	Param  int     // ArgName: its place, from 1, among the parameters of the definition around
	Fields []Prop  // ArgObject
	Items  []Arg   // ArgArray
}

// Prop is one property of an object argument.
type Prop struct {
	Name  string
	Line  int
	Value Arg
}

// Super is a call "super(…)" in the constructor of Class.
type Super struct {
	Class string
	Line  int
	Args  []Arg
}

type siteAt struct{ at, def int }

// supers records the calls of a base constructor that pass a constant first:
// the base may register by it.
func (p *parser) supers() {
	for i := range p.t {
		if p.t[i].text != "super" || !p.is(i+1, "(") {
			continue
		}
		a := i + 2
		if a >= len(p.t) || p.t[a].kind != tString && !(p.ident(a) && (p.is(a+1, ".") || p.t[a].text == strings.ToUpper(p.t[a].text))) {
			continue
		}
		s := Super{Class: strings.Clone(p.classAt(i)), Line: p.line(i), Args: p.args(i+1, 0)}
		for j := range s.Args {
			s.Args[j].own()
		}
		p.f.Supers = append(p.f.Supers, s)
	}
}

type initKey struct {
	scope span
	name  string
}

type siteState struct {
	want     Want
	wanted   map[string]bool
	anywhere []string
	decos    []siteAt // at is the token after "@"
	calls    []int    // the member or constructor name of each recorded call
	inits    map[initKey]int
	finits   map[[2]string]int // class, field -> the first token of its value
	params   map[initKey]int
	roots    map[int]int
	chains   map[int]*Chain
	segAt    map[*Chain][]int // the name or "(" token of each Seg
}

func (p *parser) interest(spec string) {
	if p.sites.want == nil {
		return
	}
	for _, name := range p.sites.want(spec) {
		if p.sites.wanted == nil {
			p.sites.wanted = map[string]bool{}
			p.sites.inits, p.sites.params = map[initKey]int{}, map[initKey]int{}
			p.sites.finits = map[[2]string]int{}
		}
		p.sites.wanted[name] = true
	}
}

// called records the call of the name at i when it may register a handler.
func (p *parser) siteAt(i int) {
	if p.sites.want == nil {
		return
	}
	open := p.openOf(i)
	if open < 0 {
		return
	}
	name := p.t[i].text
	first, str := p.str(open + 1)
	switch {
	case p.is(i-1, "new"):
		if p.sites.wanted["new"] {
			p.sites.calls = append(p.sites.calls, i)
		}
	case p.sites.wanted[name]:
		p.sites.calls = append(p.sites.calls, i)
	case str && strings.HasPrefix(first, "/") && slices.Contains(p.sites.anywhere, name):
		p.sites.calls = append(p.sites.calls, i)
	}
}

// LazyImports, asked for every file, records each call that takes an object
// with a lazy import in it.
const LazyImports = "=> import"

// lazyCalls are the callees of such calls, found in one walk.
func (p *parser) lazyCalls() (out []int) {
	var open []int
	last := -1
	for i, t := range p.t {
		switch {
		case t.kind == tPunct && (t.text == "(" || t.text == "[" || t.text == "{"):
			open = append(open, i)
		case t.kind == tPunct && (t.text == ")" || t.text == "]" || t.text == "}"):
			open = open[:max(len(open)-1, 0)]
		case t.text == "import" && p.is(i-1, "=>"):
			k := len(open) - 1
			for k >= 0 && p.is(open[k], "{") {
				k--
			}
			if k >= 0 && k < len(open)-1 && p.is(open[k], "(") && p.ident(open[k]-1) && open[k] != last {
				last = open[k]
				out = append(out, last-1)
			}
		}
	}
	return out
}

// allCalls is what ParseSites asks a Want for in every file: nothing from one
// that records by imports.
const allCalls = "*"

// ParseCalls reads the calls of the names given, wherever they are made, for a
// caller that has proven them to register.
func ParseCalls(src []byte, jsx, typed bool, names []string) *File {
	return ParseSites(src, jsx, typed, func(spec string) []string {
		if spec == allCalls {
			return names
		}
		return nil
	})
}

// str is the value of the string at token i; a template with a substitution
// has none.
func (p *parser) str(i int) (string, bool) {
	switch {
	case i < 0 || i >= len(p.t) || p.t[i].kind != tString:
		return "", false
	case p.t[i].text != "`":
		return p.t[i].text, true
	}
	v, ok := p.plain[i]
	return v, ok && !strings.HasPrefix(v, substituted)
}

// scope is where name is declared as seen from token at: the first token of
// that scope, -1 when the file does not declare it.
func (p *parser) scope(at int, name string) (from int, module bool) {
	s, ok := p.scopeOf(at, name)
	if !ok {
		return -1, false
	}
	return s.from, s == p.module()
}

// openOf is the "(" of the call of the name at i, or -1.
func (p *parser) openOf(i int) int {
	j := i + 1
	if p.is(j, "?.") {
		j++
	}
	if p.is(j, "<") {
		if c := p.typeArgs(j); c >= 0 {
			j = c + 1
		}
	}
	if p.is(j, "(") {
		return j
	}
	return -1
}

// root is the first token of the chain that the member at i ends, or -1.
// Each step back is kept, so that a long chain is walked once, not once a call.
func (p *parser) root(i int) (first int) {
	var walked []int
	defer func() {
		for _, k := range walked {
			p.sites.roots[k] = first
		}
	}()
	for p.is(i-1, ".") || p.is(i-1, "?.") {
		if r, ok := p.sites.roots[i]; ok {
			return r
		}
		walked = append(walked, i)
		o := i - 2
		for p.is(o, "!") {
			o--
		}
		for p.is(o, ")") && p.match[o] > 0 {
			o = p.match[o] - 1
			if p.is(o, ">") {
				for depth := 0; o > 0; o-- {
					if p.is(o, ">") {
						depth++
					} else if p.is(o, "<") {
						if depth--; depth == 0 {
							o--
							break
						}
					}
				}
			}
		}
		if !p.ident(o) {
			return -1
		}
		i = o
	}
	return i
}

// declared is the scope that declares name as seen from token at.
func (p *parser) scopeOf(at int, name string) (span, bool) {
	for k := p.nest.at[at]; k >= 0; k = p.nest.parent[k] {
		p.spend(1)
		if _, ok := p.scopes[p.nest.spans[k]][name]; ok {
			return p.nest.spans[k], true
		}
	}
	return span{}, false
}

// chain reads the expression that starts at token start, which may be "new".
func (p *parser) chain(start, depth int) *Chain {
	k := start
	c := &Chain{}
	if p.is(k, "new") {
		c.New = true
		k++
	}
	if !p.ident(k) || depth > 3 {
		return nil
	}
	if got, ok := p.sites.chains[k]; ok {
		return got
	}
	first := k
	p.sites.chains[first] = c
	c.Name = p.t[k].text
	at := []int{}
	switch {
	case c.Name == "this" && p.is(k+1, ".") && p.ident(k+2):
		class, field := p.classAt(k), p.t[k+2].text
		c.Name = "this." + field
		if v, ok := p.sites.finits[[2]string{class, field}]; ok {
			c.Made = p.chain(v, depth+1)
		}
		for _, f := range p.fields {
			p.spend(1)
			if f.class == class && f.name == field && f.typ != "" {
				t := p.lookup(k, f.typ)
				t.Type = f.typ
				c.Type = &t
			}
		}
		k += 3
	default:
		c.Root = p.lookup(k, c.Name)
		c.Scope = -1
		if scope, ok := p.scopeOf(k, c.Name); ok {
			c.Module, c.Scope = scope == p.module(), scope.from
			if v, found := p.sites.inits[initKey{scope, c.Name}]; found && v != start {
				c.Made = p.chain(v, depth+1)
			}
		}
		if c.Root.Type != "" && c.Root.Type != "this" {
			t := p.lookup(k, c.Root.Type)
			t.Type = c.Root.Type
			c.Type = &t
		}
		k++
	}
	for k < len(p.t) {
		if len(c.Segs) == maxSegs {
			p.f.SitesLost = true
			break
		}
		seg := Seg{Line: p.line(k)}
		tok := k
		switch {
		case p.is(k, "!"):
			k++
			continue
		case p.is(k, "<"):
			if e := p.typeArgs(k); e >= 0 {
				k = e + 1
				continue
			}
		case p.is(k, "("):
			seg.Call = true
		case (p.is(k, ".") || p.is(k, "?.")) && p.ident(k+1):
			tok = k + 1
			seg.Name, seg.Line = p.t[tok].text, p.line(tok)
			k += 2
			if o := p.openOf(tok); o >= 0 {
				seg.Call, k = true, o
			}
		default:
			c.own()
			p.sites.segAt[c] = at
			return c
		}
		if !seg.Call && seg.Name == "" {
			break
		}
		if seg.Call {
			seg.Args = p.args(k, depth)
			k = p.end(k) + 1
		}
		seg.End, seg.From, seg.To = p.line(k-1), int32(tok), int32(k-1)
		c.Segs, at = append(c.Segs, seg), append(at, tok)
	}
	p.sites.segAt[c] = at
	return c
}

// parts is the ranges between the top-level commas inside the brackets at open.
func (p *parser) parts(open int, visit func(from, to int)) {
	from, last := open+1, p.end(open)
	for k := from; k <= last; k++ {
		switch {
		case k == last || p.is(k, ","):
			if k > from {
				visit(from, k-1)
			}
			from = k + 1
		case p.is(k, "(") || p.is(k, "[") || p.is(k, "{"):
			k = p.end(k)
		}
	}
}

func (p *parser) args(open, depth int) []Arg {
	var out []Arg
	p.parts(open, func(from, to int) {
		if len(out) < 8 {
			out = append(out, p.arg(from, to, depth))
		}
	})
	return out
}

// written is the source of the tokens from..to, short.
func (p *parser) written(from, to int) string {
	var b strings.Builder
	for k := from; k <= to && b.Len() < 40; k++ {
		t := p.t[k]
		switch {
		case t.kind == tString && t.text == "`":
			b.WriteString("`" + strings.TrimPrefix(p.plain[k], substituted) + "`")
			k = max(k, p.substitutions(k))
		case t.kind == tString:
			b.WriteString("'" + t.text + "'")
		default:
			if k > from && (t.kind != tPunct && p.t[k-1].kind != tPunct || p.t[k-1].text == ",") {
				b.WriteByte(' ')
			}
			b.WriteString(t.text)
		}
	}
	if b.Len() >= 40 {
		return b.String()[:40] + "..."
	}
	return b.String()
}

func (p *parser) arg(from, to, depth int) Arg {
	a := Arg{Ref: -1}
	for k := from + 1; k < to; k++ { // "x as T"
		if p.is(k, "(") || p.is(k, "[") || p.is(k, "{") {
			k = p.end(k)
		} else if p.is(k, "as") || p.is(k, "satisfies") {
			to = k - 1
		}
	}
	a.Text = p.written(from, to)
	if v, ok := p.str(from); ok && from == to {
		a.Kind, a.Text = ArgString, v
		return a
	}
	if p.substitutions(from) == to {
		a.Kind, a.Items = ArgTemplate, p.pieces(from)
		return a
	}
	if from == to && p.t[from].kind == tNumber {
		a.Kind = ArgNumber
		return a
	}
	if p.is(from, "{") && p.end(from) == to && depth < 3 {
		a.Kind = ArgObject
		p.parts(from, func(x, y int) { a.Fields = append(a.Fields, p.property(x, y, depth+1)) })
		return a
	}
	if p.is(from, "[") && p.end(from) == to && depth < 3 {
		a.Kind = ArgArray
		p.parts(from, func(x, y int) { a.Items = append(a.Items, p.arg(x, y, depth+1)) })
		return a
	}
	if p.fnValue(from, to) || p.is(from, "function") || p.is(from, "async") {
		a.Kind, a.First = ArgFunc, p.firstParam(from, to)
		if to == from+6 && p.is(from, "(") && p.is(from+2, "=>") && p.is(from+3, "import") {
			a.Lazy, _ = p.str(from + 5)
		}
		return a
	}
	end := to // "x.bind(this)" is x
	if p.is(end, ")") && p.match[end] >= 2 && p.is(p.match[end]-1, "bind") && p.is(p.match[end]-2, ".") {
		end = p.match[end] - 3
	}
	k := from
	for p.ident(k) && k < end && (p.is(k+1, ".") || p.is(k+1, "?.")) {
		k += 2
	}
	if k == end && p.ident(end) {
		a.Kind, a.Text = ArgName, p.written(from, end)
		a.Bind, a.Scope = p.lookup(from, p.t[from].text), -1
		if scope, ok := p.scopeOf(from, p.t[from].text); ok {
			a.Module, a.Scope = scope == p.module(), scope.from
			if d := p.enclosing(from); d >= 0 && p.spans[d].to == scope.to && p.spans[d].from <= scope.from {
				if a.Param = p.sites.params[initKey{scope, p.t[from].text}]; a.Param > 0 && from != end {
					a.First = strings.ReplaceAll(p.membersUsed(from, end), " ", ".")
				}
			}
		}
		a.Ref = p.refAt(end)
		return a
	}
	if p.is(to, ")") && p.match[to] > from && depth < 2 {
		for _, in := range p.args(p.match[to], depth+1) {
			if in.Kind == ArgFunc {
				a.Kind, a.First = ArgFunc, in.First
			}
		}
		if a.Kind == ArgOther && p.ident(from) {
			a.Kind, a.Bind = ArgCall, p.lookup(from, p.t[from].text)
			if p.sites.wanted["repeat"] {
				a.First = p.membersUsed(from, to)
			}
		}
	}
	return a
}

// substitutions is the last token of the template at i that has substitutions,
// which the lexer writes as a bracketed group each after it; -1 for any other
// token.
func (p *parser) substitutions(i int) int {
	if i < 0 || i >= len(p.t) || p.t[i].kind != tString || p.t[i].text != "`" || !strings.HasPrefix(p.plain[i], substituted) {
		return -1
	}
	for p.is(i+1, "(") {
		i = p.end(i + 1)
	}
	return i
}

// membersUsed are the member names written in from..to.
func (p *parser) membersUsed(from, to int) string {
	var names []string
	for k := from + 1; k <= to; k++ {
		if p.ident(k) && p.is(k-1, ".") {
			names = append(names, p.t[k].text)
		}
	}
	return strings.Join(names, " ")
}

// firstParam is the first parameter of the first function written in from..to.
func (p *parser) firstParam(from, to int) string {
	name := func(k int) string {
		if p.ident(k) && k <= to {
			return p.t[k].text
		}
		return ""
	}
	for k := from; k <= to; k++ {
		switch {
		case p.is(k, "function"):
			for k < to && !p.is(k, "(") {
				k++
			}
			return name(k + 1)
		case p.is(k, "(") && (p.is(p.end(k)+1, "=>") || p.is(p.end(k)+1, ":")):
			return name(k + 1)
		case p.ident(k) && p.is(k+1, "=>"):
			return p.t[k].text
		}
	}
	return ""
}

// pieces is what the template at token i: its text, and each
// substitution as the name it is or as it is written.
func (p *parser) pieces(i int) (out []Arg) {
	rest := strings.TrimPrefix(p.plain[i], substituted)
	for rest != "" {
		before, after, found := strings.Cut(rest, "${")
		if before != "" {
			out = append(out, Arg{Kind: ArgString, Text: before, Ref: -1})
		}
		if !found {
			break
		}
		depth, end := 1, 0
		for ; end < len(after); end++ {
			if after[end] == '{' {
				depth++
			} else if after[end] == '}' {
				if depth--; depth == 0 {
					break
				}
			}
		}
		expr := strings.TrimSpace(after[:end])
		rest = after[min(end+1, len(after)):]
		a := Arg{Kind: ArgOther, Text: expr, Ref: -1}
		if dottedName(expr) {
			first, _, _ := strings.Cut(expr, ".")
			a.Kind, a.Bind = ArgName, p.lookup(i, first)
			a.Scope, a.Module = p.scope(i, first)
		}
		out = append(out, a)
	}
	return out
}

func dottedName(s string) bool {
	for _, r := range s {
		if !(r == '.' || r == '_' || r == '$' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
			return false
		}
	}
	return s != "" && (s[0] < '0' || s[0] > '9')
}

func (p *parser) property(from, to, depth int) Prop {
	f := Prop{Value: Arg{Ref: -1}}
	k := from
	for p.is(k, "async") || p.is(k, "get") || p.is(k, "set") || p.is(k, "*") {
		if p.is(k+1, ":") || p.is(k+1, "(") {
			break
		}
		k++
	}
	if k > to {
		return f
	}
	f.Name, f.Line = p.t[k].text, p.line(k)
	switch {
	case p.is(k+1, ":"):
		if k+2 <= to {
			f.Value = p.arg(k+2, to, depth)
		}
	case p.is(k+1, "(") || p.is(k+1, "<"):
		f.Value.Kind, f.Value.Text = ArgFunc, f.Name
	case k == to:
		f.Value = p.arg(k, to, depth)
	}
	return f
}

// refAt is the use at token at, or -1; only after bind, which sorts pend.
func (p *parser) refAt(at int) int {
	i, _ := slices.BinarySearchFunc(p.pend, at, func(q pending, at int) int { return q.at - at })
	for ; i < len(p.pend) && p.pend[i].at == at; i++ {
		if q := p.pend[i]; q.ref >= 0 {
			return q.ref
		}
	}
	return -1
}

// collectSites turns the recorded tokens into Sites and Made. They are
// an extra: what stops here, a spent budget also, costs the sites and nothing
// else of the file.
func (p *parser) collectSites() {
	defer func() {
		if recover() != nil {
			p.f.Sites, p.f.Made, p.f.SitesLost = nil, nil, true
		}
	}()
	// Their own budget, so that the definitions and uses never share it.
	p.left = baseSteps + parseStepsPerWord*len(p.t)
	p.collect()
}

func (p *parser) collect() {
	s := &p.sites
	if s.want == nil {
		return
	}
	s.chains, s.segAt, s.roots = map[int]*Chain{}, map[*Chain][]int{}, map[int]int{}
	if s.wanted["@"] {
		for _, d := range s.decos {
			// Only the decorators of a module that asks for them are read.
			if b := p.lookup(d.at, p.t[d.at].text); b.Kind != Imported || !slices.Contains(s.want(b.Spec), "@") {
				continue
			}
			c := p.chain(d.at, 0)
			if c == nil {
				continue
			}
			p.f.Sites = append(p.f.Sites, Site{Def: d.def, Decorator: true, Chain: c, Seg: slices.IndexFunc(c.Segs, func(g Seg) bool { return g.Call })})
		}
	}
	if s.wanted[LazyImports] {
		for _, i := range p.lazyCalls() {
			if !slices.Contains(s.calls, i) {
				s.calls = append(s.calls, i)
			}
		}
	}
	if len(p.f.Extends) > 0 {
		p.supers()
	}
	for _, i := range s.calls {
		start := p.root(i)
		if start < 0 {
			continue
		}
		if p.is(start-1, "new") {
			start--
		}
		c := p.chain(start, 0)
		if c == nil {
			continue
		}
		seg, found := slices.BinarySearch(s.segAt[c], i)
		if !found { // the call of the name itself: "new Worker(…)"
			seg = slices.IndexFunc(c.Segs, func(g Seg) bool { return g.Call && g.Name == "" })
		}
		if seg >= 0 {
			p.f.Sites = append(p.f.Sites, Site{Def: p.enclosing(i), Chain: c, Seg: seg})
		}
	}
}

// exportedValue records what made the module variable name, exported as export.
func (p *parser) exportedValue(export, name string) {
	v, ok := p.sites.inits[initKey{p.module(), name}]
	if !ok || len(p.sites.wanted) == 0 {
		return
	}
	if p.sites.chains == nil {
		p.sites.chains, p.sites.segAt = map[int]*Chain{}, map[*Chain][]int{}
	}
	if c := p.chain(v, 0); c != nil {
		if p.f.Made == nil {
			p.f.Made = map[string]*Chain{}
		}
		p.f.Made[strings.Clone(export)] = c
	}
}

// own copies the strings of the chain out of the source.
func (c *Chain) own() {
	c.Name = strings.Clone(c.Name)
	ownBinding(&c.Root)
	if c.Type != nil {
		ownBinding(c.Type)
	}
	for i := range c.Segs {
		c.Segs[i].Name = strings.Clone(c.Segs[i].Name)
		for j := range c.Segs[i].Args {
			c.Segs[i].Args[j].own()
		}
	}
}

func (a *Arg) own() {
	a.Text, a.First, a.Lazy = strings.Clone(a.Text), strings.Clone(a.First), strings.Clone(a.Lazy)
	ownBinding(&a.Bind)
	for i := range a.Fields {
		a.Fields[i].Name = strings.Clone(a.Fields[i].Name)
		a.Fields[i].Value.own()
	}
	for i := range a.Items {
		a.Items[i].own()
	}
}

func ownBinding(b *Binding) {
	b.Spec, b.Name, b.Type = strings.Clone(b.Spec), strings.Clone(b.Name), strings.Clone(b.Type)
}
