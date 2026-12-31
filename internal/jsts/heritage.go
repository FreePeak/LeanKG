package jsts

// Who may extend what, told from the tokens of one file: every head of a class
// or interface with the bases it names, what gives a name in them its meaning,
// and where a name is held as a value that a computed base may be. Nothing here
// is resolved: that is for the caller, who sees the other files.

import (
	"slices"
	"strings"
)

// Heritage is what one file says of heritage.
type Heritage struct {
	Heads   []Head
	Imports map[string]Import // local name -> what it imports
	// Top is the keyword each name is declared with at the top of the module,
	// "class" winning over a declaration merged with it.
	Top map[string]string
	// Types are the names that a class, interface or type alias declares here,
	// "interface" winning: a value of the name may be declared beside it.
	Types map[string]string
	// Rebound are the names that something inside the file may bind again, so
	// that an import or a top declaration need not be what a use of them means.
	Rebound map[string]bool
	// Aliases are the types and imports that name another type as it is.
	Aliases []Alias
	// Renames are "N as M" of an import or export, and "N: M" of a pattern that
	// a dynamic import fills.
	Renames [][2]string
	// Defaults are the names the module gives as its default export; Passes the
	// specifiers whose default it hands on.
	Defaults, Passes []string

	t     []token
	match []int
	heads []bool // tokens that are part of a head's base
	// classes holds the "{" of each class body seen so far.
	classes map[int]bool
	// outer and members are the values declared by the module and by its
	// namespaces.
	outer, members map[string]bool
}

// Import is the module and the exported name behind a local one: "default",
// "*" for the module, "=" for "import x = require()".
type Import struct{ Spec, Name string }

// Head is one class or interface head that names a base. Name is "" for a class
// expression without one. Nested: not at the top of a module or namespace.
type Head struct {
	Name              string
	Line              int
	Interface, Nested bool
	Bases             []Base
}

// Base is one base a head names: the chain of names, whether the value is
// computed, the names given to a call directly (not inside an object or array),
// and the names of the type arguments.
type Base struct {
	Line             int
	Implements, Call bool
	Path             []string
	Args, TypeArgs   []string
}

// Alias is a name declared as another type: Of are the last names of the chains
// it stands for.
type Alias struct {
	Name string
	Of   []string
}

// Held is one use of a name as a value: something may keep it. Prototype: its
// prototype is linked to another, which is inheritance no head says. Base: it
// is part of a head's base, listed only to be counted.
type Held struct {
	Line            int
	Name            string
	Prototype, Base bool
}

// ReadHeritage reads src; ok is false when part of it was not read as what it is.
func ReadHeritage(src string, jsx bool) (h *Heritage, ok bool) {
	h = &Heritage{Imports: map[string]Import{}, Top: map[string]string{}, Types: map[string]string{}, Rebound: map[string]bool{}, classes: map[int]bool{}, outer: map[string]bool{}, members: map[string]bool{}}
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	toks, _, _, lost := lex(src, jsx, nil)
	h.t, h.match, h.heads = toks, make([]int, len(toks)), make([]bool, len(toks))
	h.read()
	// A name written with a unicode escape is not read as that name.
	return h, !lost && !slices.ContainsFunc(toks, func(t token) bool { return t.kind == tPunct && t.text == `\` })
}

func (h *Heritage) is(i int, text string) bool {
	return i >= 0 && i < len(h.t) && h.t[i].kind != tString && h.t[i].text == text
}

func (h *Heritage) ident(i int) bool { return i >= 0 && i < len(h.t) && h.t[i].kind == tIdent }

func (h *Heritage) name(i int) string {
	if h.ident(i) {
		return strings.Clone(h.t[i].text)
	}
	return ""
}

// end is the token that closes the bracket at i, the last token without one.
func (h *Heritage) end(i int) int {
	if i >= 0 && i < len(h.t) && h.match[i] > i {
		return h.match[i]
	}
	return len(h.t) - 1
}

// angle is the ">" that closes the "<" at i, i when there is none.
func (h *Heritage) angle(i int) int {
	depth := 0
	for j := i; j < len(h.t); j++ {
		switch {
		case h.is(j, "<"):
			depth++
		case h.is(j, ">"):
			if depth--; depth == 0 {
				return j
			}
		case h.is(j, "("), h.is(j, "{"), h.is(j, "["):
			j = h.end(j)
		case h.is(j, ";"), h.is(j, ")"), h.is(j, "}"), h.is(j, "]"):
			return i
		}
	}
	return i
}

func (h *Heritage) read() {
	var open []int
	for i := range h.t {
		if h.t[i].kind != tPunct {
			continue
		}
		switch h.t[i].text {
		case "(", "{", "[":
			open = append(open, i)
		case ")", "}", "]":
			if n := len(open); n > 0 {
				h.match[open[n-1]], h.match[i] = i, open[n-1]
				open = open[:n-1]
			}
		}
	}
	// The brackets around each token, and how many of them are no namespace.
	open = open[:0]
	inner := 0
	for i := 0; i < len(h.t); i++ {
		switch {
		case h.is(i, "("), h.is(i, "{"), h.is(i, "["):
			around := -1
			if len(open) > 0 {
				around = open[len(open)-1]
			}
			h.group(i, around)
			open = append(open, i)
			if !h.namespaceBody(i) {
				inner++
			}
			continue
		case h.is(i, ")"), h.is(i, "}"), h.is(i, "]"):
			if n := len(open); n > 0 {
				if !h.namespaceBody(open[n-1]) {
					inner--
				}
				open = open[:n-1]
			}
			continue
		case !h.ident(i):
			continue
		}
		around := -1
		if len(open) > 0 {
			around = open[len(open)-1]
		}
		h.word(i, inner > 0, around)
	}
}

// namespaceBody reports that the "{" at i opens a namespace or a global block.
func (h *Heritage) namespaceBody(i int) bool {
	if !h.is(i, "{") {
		return false
	}
	j := i - 1
	for h.ident(j) && h.is(j-1, ".") {
		j -= 2
	}
	return h.ident(j) && (h.is(j-1, "namespace") || h.is(j-1, "module")) || h.is(i-1, "global") && h.is(i-2, "declare")
}

var declarators = words("function const let var class interface type enum namespace")

func (h *Heritage) word(i int, nested bool, around int) {
	text := h.t[i].text
	if h.is(i-1, ".") || h.is(i-1, "?.") {
		if text == "exports" && h.is(i-2, "module") && h.is(i+1, "=") {
			h.defaultName(i + 2)
		}
		return
	}
	// A declaration of this name, or something that may bind it again.
	prev := h.name(i - 1)
	// A property of the name of a keyword declares nothing, nor does a variable
	// of the name of a contextual one that ends its line.
	if h.is(i-2, ".") || h.is(i-2, "?.") || h.t[i].nl && (prev == "type" || prev == "namespace" || prev == "interface") {
		prev = ""
	}
	switch {
	case declarators[prev] || h.is(i-1, "*") && h.is(i-2, "function"):
		keyword := prev
		if keyword == "" {
			keyword = "function"
		}
		switch {
		case prev == "type" && (h.is(i-2, "import") || h.is(i-2, "export") && h.is(i+1, "from")):
			return
		}
		if (prev == "class" || prev == "interface" || prev == "type") && h.Types[text] != "interface" {
			h.Types[h.name(i)] = prev
		}
		switch {
		case nested:
			h.Rebound[h.name(i)] = true
		case h.Top[text] != "class":
			h.Top[h.name(i)] = keyword
		}
		// A value of a namespace shadows the module's of its name.
		if !nested && prev != "interface" && prev != "type" && prev != "namespace" {
			declared := h.outer
			if around >= 0 {
				declared = h.members
			}
			declared[h.name(i)] = true
			if h.outer[text] && h.members[text] {
				h.Rebound[h.name(i)] = true
			}
		}
	case h.is(i+1, "=>") && !h.returnType(i, around):
		h.Rebound[h.name(i)] = true
	case h.assignedName(i, around):
		h.Rebound[h.name(i)] = true
	}
	switch text {
	case "class":
		if !h.is(i+1, ":") && !h.is(i+1, "(") && !h.is(i+1, "=") && !h.is(i+1, ",") && !h.is(i+1, ")") && !h.is(i+1, "?") {
			h.head(i, false, nested)
		}
	case "interface":
		if h.ident(i+1) && (h.is(i+2, "<") || h.is(i+2, "{") || h.is(i+2, "extends")) {
			h.head(i, true, nested)
		}
	case "import":
		if !h.is(i+1, "(") && !h.is(i+1, ".") {
			h.importStatement(i)
		}
	case "export":
		h.exportStatement(i)
	case "type":
		if h.ident(i+1) && !h.is(i-1, "import") {
			h.alias(i)
		}
	case "default":
		// "const { default: x } = await import(…)"
		if h.is(i+1, ":") && h.ident(i+2) && (h.is(i-1, "{") || h.is(i-1, ",")) {
			h.Renames = append(h.Renames, [2]string{"default", h.name(i + 2)})
		}
	}
}

// returnType reports that the name at i, before "=>", is proven to be the
// return type of an arrow: "): N", "): A | N", "): x is N". No conditional or
// case before it at this level may own that ":"; in doubt it is not one.
func (h *Heritage) returnType(i, around int) bool {
	k := i - 1
	if h.is(k, "is") && h.ident(k-1) {
		k -= 2
	}
	for (h.is(k, "|") || h.is(k, "&")) && h.ident(k-1) {
		k -= 2
	}
	if !h.is(k, ":") || !h.is(k-1, ")") {
		return false
	}
	for k--; k > around; k-- {
		switch {
		case h.is(k, ")"), h.is(k, "]"), h.is(k, "}"):
			if k = h.match[k]; k == 0 {
				return false // no partner, or the first token of the file
			}
		case h.is(k, "case"), h.is(k, "?") && !h.is(k+1, ":"), h.is(k, "?.") && h.t[k+1].kind == tNumber:
			return false
		case h.is(k, ";"), (h.is(k, "const") || h.is(k, "let") || h.is(k, "var")) && h.ident(k+1):
			return true // a statement starts here, and no ":" reaches over it
		}
	}
	return true
}

func (h *Heritage) head(i int, isInterface, nested bool) {
	out := Head{Line: int(h.t[i].line), Interface: isInterface, Nested: nested}
	j := i + 1
	if h.ident(j) && !h.is(j, "extends") && !h.is(j, "implements") {
		out.Name = h.name(j)
		j++
	}
	if h.is(j, "<") {
		j = h.angle(j) + 1
	}
	for h.is(j, "extends") || h.is(j, "implements") {
		implemented := h.is(j, "implements")
		for {
			b, next := h.base(j + 1)
			b.Implements = implemented
			out.Bases = append(out.Bases, b)
			if j = next; !h.is(j, ",") {
				break
			}
		}
	}
	if !isInterface && h.is(j, "{") {
		h.classes[j] = true
	}
	if len(out.Bases) > 0 {
		h.Heads = append(h.Heads, out)
	}
}

// base reads the base expression at i and returns the token after it.
func (h *Heritage) base(i int) (b Base, next int) {
	from := i
	defer func() {
		for k := from; k < next && k < len(h.heads); k++ {
			// What an object or an array of the base holds is kept by it.
			if h.is(k, "{") || h.is(k, "[") {
				k = h.end(k)
				continue
			}
			h.heads[k] = true
		}
	}()
	if i >= len(h.t) {
		return b, i
	}
	b.Line = int(h.t[i].line)
	switch {
	case h.is(i, "("):
		b.Call = true
		b.Args = h.names(b.Args, i+1, h.end(i))
		i = h.end(i) + 1
	case h.ident(i):
		b.Path = append(b.Path, h.name(i))
		i++
	default:
		return b, i
	}
	for i < len(h.t) {
		switch {
		case (h.is(i, ".") || h.is(i, "?.")) && h.ident(i+1):
			if b.Call {
				b.Args = append(b.Args, h.name(i+1))
			} else {
				b.Path = append(b.Path, h.name(i+1))
			}
			i += 2
		case h.is(i, "<"):
			c := h.angle(i)
			for k := i + 1; k < c; k++ {
				if h.ident(k) {
					b.TypeArgs = append(b.TypeArgs, h.name(k))
				}
			}
			i = max(c, i) + 1
		case h.is(i, "("), h.is(i, "["):
			b.Call = true
			b.Args = h.names(b.Args, i+1, h.end(i))
			i = h.end(i) + 1
		case h.is(i, "!"):
			i++
		default:
			return b, i
		}
	}
	return b, i
}

// names adds the names between from and to, but those inside an object or an
// array: a call that is given an object does not give its values as they are.
func (h *Heritage) names(out []string, from, to int) []string {
	for k := from; k < to; k++ {
		switch {
		case h.is(k, "{"), h.is(k, "["):
			k = h.end(k)
		case h.ident(k):
			out = append(out, h.name(k))
		}
	}
	return out
}

func (h *Heritage) importStatement(i int) {
	j := i + 1
	if h.is(j, "type") && !h.is(j+1, "from") && !h.is(j+1, ",") && !h.is(j+1, "=") {
		j++
	}
	if h.ident(j) && h.is(j+1, "=") { // import x = require("s"), import x = a.B
		name := h.name(j)
		if h.is(j+2, "require") && h.is(j+3, "(") && j+4 < len(h.t) {
			h.Imports[name] = Import{strings.Clone(h.t[j+4].text), "="}
			return
		}
		last := j + 2
		for h.is(last+1, ".") {
			last += 2
		}
		h.Top[name] = "import"
		h.Aliases = append(h.Aliases, Alias{name, []string{h.name(last)}})
		return
	}
	var locals [][2]string // local, exported
	for ; j < len(h.t) && !h.is(j, "from"); j++ {
		switch {
		case h.is(j, "{"):
			for k := j + 1; k < h.end(j); k++ {
				if h.is(k, "type") && h.ident(k+1) && !h.is(k+1, "as") {
					continue
				}
				if !h.ident(k) && h.t[k].kind != tString {
					continue
				}
				exported := strings.Clone(h.t[k].text)
				local := exported
				if h.is(k+1, "as") {
					local, k = h.name(k+2), k+2
				}
				locals = append(locals, [2]string{local, exported})
			}
			j = h.end(j)
		case h.is(j, "*") && h.is(j+1, "as"):
			locals = append(locals, [2]string{h.name(j + 2), "*"})
			j += 2
		case h.ident(j):
			locals = append(locals, [2]string{h.name(j), "default"})
		case h.is(j, ","):
		default:
			return
		}
	}
	if !h.is(j, "from") || j+1 >= len(h.t) || h.t[j+1].kind != tString {
		return
	}
	spec := strings.Clone(h.t[j+1].text)
	for _, l := range locals {
		h.Imports[l[0]] = Import{spec, l[1]}
		if l[0] != l[1] && l[1] != "*" {
			h.Renames = append(h.Renames, [2]string{l[1], l[0]})
		}
	}
}

func (h *Heritage) exportStatement(i int) {
	j := i + 1
	if h.is(j, "type") && h.is(j+1, "{") {
		j++
	}
	switch {
	case h.is(j, "default"):
		j++
		for h.is(j, "abstract") || h.is(j, "class") || h.is(j, "interface") || h.is(j, "function") || h.is(j, "async") {
			j++
		}
		if !h.is(j+1, "(") && !h.is(j+1, ".") {
			h.defaultName(j)
		}
	case h.is(j, "="):
		h.defaultName(j + 1)
	case h.is(j, "{"):
		end := h.end(j)
		spec := ""
		if h.is(end+1, "from") && end+2 < len(h.t) {
			spec = strings.Clone(h.t[end+2].text)
		}
		for k := j + 1; k < end; k++ {
			if !h.ident(k) {
				continue
			}
			local, exported := h.name(k), h.name(k)
			if h.is(k+1, "as") {
				exported, k = h.name(k+2), k+2
			}
			if local != exported {
				h.Renames = append(h.Renames, [2]string{local, exported})
			}
			switch {
			case exported == "default" && local == "default":
				h.Passes = append(h.Passes, spec)
			case exported == "default":
				h.defaultAs(local)
			}
		}
	}
}

func (h *Heritage) defaultName(i int) {
	if h.ident(i) && !h.is(i, "new") {
		h.defaultAs(h.name(i))
	}
}

func (h *Heritage) defaultAs(name string) {
	if !slices.Contains(h.Defaults, name) {
		h.Defaults = append(h.Defaults, name)
	}
}

// alias reads "type N<…> = …" at i: the chains that N stands for as they are,
// those of an intersection and of "InstanceType<typeof x>".
func (h *Heritage) alias(i int) {
	j := i + 2
	if h.is(j, "<") {
		j = h.angle(j) + 1
	}
	if !h.is(j, "=") {
		return
	}
	out := Alias{Name: h.name(i + 1)}
	for j++; h.is(j, "&") || h.is(j, "|") || h.ident(j) || h.is(j, "(") || h.is(j, "{"); j++ {
		if h.is(j, "&") || h.is(j, "|") {
			continue
		}
		if h.is(j, "(") || h.is(j, "{") {
			j = h.end(j)
		} else {
			for h.is(j+1, ".") && h.ident(j+2) {
				j += 2
			}
			if h.is(j, "InstanceType") && h.is(j+1, "<") && h.is(j+2, "typeof") {
				c := h.angle(j + 1)
				out.Of = append(out.Of, h.name(c-1))
				j = c
			} else {
				out.Of = append(out.Of, h.name(j))
				if h.is(j+1, "<") {
					c := h.angle(j + 1)
					// What N<T> passes on, T may stand for too.
					if PassesOn(h.name(j)) {
						for k := j + 2; k < c; k++ {
							if h.ident(k) {
								out.Of = append(out.Of, h.name(k))
							}
						}
					}
					j = max(c, j)
				}
			}
		}
		if !h.is(j+1, "&") && !h.is(j+1, "|") {
			break
		}
	}
	if len(out.Of) > 0 {
		h.Aliases = append(h.Aliases, out)
	}
}

// Builtin reports that name is a type of the language's own library, which a
// declaration of the project may or may not add to.
func Builtin(name string) bool { return builtinType[name] }

// Values is where one of names is held as a value: passed, stored or returned.
// A declaration, an import or export, "new", "instanceof", "typeof", a call, a
// property key and a member of it keep nothing. A use in a type is listed too:
// the tokens do not tell it apart.
func (h *Heritage) Values(names map[string]bool) (out []Held) {
	code := Code{h.t}
	var calls []int // the "(" open here
	for i, t := range h.t {
		switch {
		case h.is(i, "("):
			calls = append(calls, i)
		case h.is(i, ")") && len(calls) > 0:
			calls = calls[:len(calls)-1]
		}
		if t.kind != tIdent || !names[t.text] || t.tag {
			continue
		}
		if h.heads[i] {
			out = append(out, Held{Line: int(t.line), Name: strings.Clone(t.text), Base: true})
			continue
		}
		first := i
		for h.is(first-1, ".") && h.ident(first-2) {
			first -= 2
		}
		prev, next := code.text(first-1), code.text(i+1)
		at := Held{Line: int(t.line), Name: strings.Clone(t.text)}
		linked := len(calls) > 0 && (h.is(calls[len(calls)-1]-1, "inherits") || h.is(calls[len(calls)-1]-1, "setPrototypeOf") || h.is(calls[len(calls)-1]-1, "create"))
		switch {
		case (next == "." || next == "?.") && h.is(i+2, "prototype"):
			if !linked && !h.is(first-1, "=") {
				continue
			}
			at.Prototype = true
		case linked:
			at.Prototype = true
		case code.declares(i) || code.clause(i) || code.clause(first) ||
			declarators[prev] || prev == "import" || prev == "*" || prev == "as" && code.text(first-2) == "*" ||
			prev == "new" || prev == "instanceof" || prev == "typeof" || next == "instanceof" ||
			next == "." || next == "?." || next == "(" ||
			next == ":" && (prev == "{" || prev == ",") || next == "=" && (prev == "{" || prev == ";" || prev == "}") ||
			prev == "default" && code.text(first-2) == "export" || prev == "=" && code.text(first-2) == "export":
			continue
		}
		out = append(out, at)
	}
	return out
}
