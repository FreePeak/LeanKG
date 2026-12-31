package jsts

// Where a name of heritage may be bound again, by the places the grammar has for
// a binding or an assignment target: the pattern of a declaration, of a list of
// parameters (a catch's too), of a for head or of an assignment. What may be one
// is one: a binding that is not seen makes a list of heirs "complete" and false,
// one too many only makes a row "possible".

var (
	assignment = words("= += -= *= /= %= **= &&= ||= ??= &= |= ^=")
	// typeOperator stands before a type and before no target.
	typeOperator = words("extends keyof typeof as satisfies is | &")
	// annotated stands before the name whose ":" starts a type.
	annotated = words("const let var using declare export ( , { ;")
	// indexable are the words before a "[" that opens no member of them.
	indexable = words("const let var using else of in do return yield await throw void case")
)

func (h *Heritage) assigned(i int) bool {
	return i < len(h.t) && h.t[i].kind == tPunct && assignment[h.t[i].text]
}

// target binds what the name or pattern at i gives values to. A member of an
// object is none.
func (h *Heritage) target(i int) {
	switch {
	case h.is(i, "{"), h.is(i, "["):
		for j, end := i+1, h.end(i); j < end; j = h.element(j, end) {
			if h.is(j, "...") {
				j++
			}
			if h.is(i, "{") { // past the key: a name, a string, a number or "[…]"
				k := j
				if h.is(k, "[") {
					k = h.end(k)
				}
				if h.is(k+1, ":") {
					j = k + 2
				}
			}
			h.target(j)
		}
	case h.is(i, "("): // "(x as T) = v"
		h.target(i + 1)
	case h.ident(i) && !h.is(i+1, ".") && !h.is(i+1, "?.") && !h.is(i+1, "[") && !h.is(i+1, "("):
		h.Rebound[h.name(i)] = true
	}
}

// element is the start of the element after the one at i in a list that ends at
// end.
func (h *Heritage) element(i, end int) int {
	for ; i < end; i++ {
		switch {
		case h.is(i, ","):
			return i + 1
		case h.is(i, "("), h.is(i, "{"), h.is(i, "["):
			i = h.end(i)
		}
	}
	return end
}

// parameterAt is the name or pattern of the parameter at i: past its
// decorators, modifiers and "...".
func (h *Heritage) parameterAt(i int) int {
	for {
		switch {
		case h.is(i, "@"):
			for i++; h.is(i+1, "."); i += 2 {
			}
			if !h.is(i, "(") { // "@(expression)"
				i++
			}
			if h.is(i, "<") {
				i = h.angle(i) + 1
			}
			if h.is(i, "(") {
				i = h.end(i) + 1
			}
		case h.is(i, "..."), modifiers[h.name(i)] && (h.ident(i+1) || h.is(i+1, "{") || h.is(i+1, "[") || h.is(i+1, "...")):
			i++
		default:
			return i
		}
	}
}

// group binds the names of the bracket at i when it is, or may be, a list of
// parameters or a pattern.
func (h *Heritage) group(i int) {
	c := h.end(i)
	if h.is(i, "(") {
		if h.assigned(c+1) && !h.typed(i) { // "(x) = v"
			h.target(i)
			return
		}
		// A list of parameters has a body, a return type or "=>" after it. What
		// has a type is a parameter in any list.
		list := h.is(c+1, "=>") || h.is(c+1, "{") || h.is(c+1, ":")
		for j := i + 1; j < c; j = h.element(j, c) {
			at := h.parameterAt(j)
			k := at
			if h.is(at, "{") || h.is(at, "[") {
				k = h.end(at)
			}
			if h.is(k+1, ":") || list && (h.is(k+1, ",") || h.is(k+1, ")") || h.is(k+1, "=") || h.is(k+1, "?")) {
				h.target(at)
			}
		}
		return
	}
	switch before := h.name(i - 1); {
	case before == "const" || before == "let" || before == "var" || before == "using":
	case !h.assigned(c+1) && !h.is(c+1, "of") && !h.is(c+1, "in"), h.typed(i):
		return
	// "x[y] = v" sets a member; "if (x) [y] = v" does not.
	case h.is(i, "[") && (h.ident(i-1) && !indexable[before] || h.is(i-1, "]") || h.is(i-1, ")") && !h.condition(i-1)):
		return
	}
	h.target(i)
}

// condition reports that the ")" at i closes the condition of a statement.
func (h *Heritage) condition(i int) bool {
	before := h.name(h.match[i] - 1)
	return before == "if" || before == "while" || before == "for"
}

// typed reports that what starts at i is proven to stand in a type: after an
// operator of types, or after the ":" of a declared name. After the ":" of a
// "case", a conditional or a label stands code.
func (h *Heritage) typed(i int) bool {
	p := i - 1
	if p < 0 || h.t[p].kind == tString {
		return false
	}
	if typeOperator[h.t[p].text] {
		return true
	}
	if !h.is(p, ":") {
		return false
	}
	if h.is(p-1, "?") || h.is(p-1, "!") {
		p--
	}
	if p--; h.is(p, "}") || h.is(p, "]") {
		p = h.match[p]
	}
	if p < 1 || !(h.ident(p) || h.is(p, "{") || h.is(p, "[")) || h.is(p, "default") || h.t[p-1].kind == tString {
		return false
	}
	return annotated[h.t[p-1].text] || modifiers[h.t[p-1].text]
}

// assignedName reports that the name at i, inside the bracket at around, is what
// an assignment or a for head gives a value to.
func (h *Heritage) assignedName(i, around int) bool {
	if h.is(i+1, "of") || h.is(i+1, "in") {
		return h.is(around, "(") && (h.is(around-1, "for") || h.is(around-1, "await") && h.is(around-2, "for"))
	}
	if !h.assigned(i+1) && !(h.is(i+1, "!") && h.is(i+2, "=")) {
		return false
	}
	// A field of a class is no binding, and "import x = require()" is its import.
	return !(around >= 0 && h.classes[around]) && !h.is(i-1, "import") && !h.typed(i)
}
