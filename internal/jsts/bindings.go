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
	annotated = words("const let var using (")
	// indexable are the words before a "[" that opens no member of them.
	indexable = words("const let var using else of in do return yield await throw void case default")
	// valueBefore stands, with an assignment operator, before a name that the
	// value of a class field assigns: the field's own name follows none of them.
	valueBefore = words("? : ( [ , => ... yield")
)

func (h *Heritage) assigned(i int) bool {
	return i < len(h.t) && h.t[i].kind == tPunct && assignment[h.t[i].text]
}

// given reports that what ends before i is given a value: an assignment
// operator follows, after any "!".
func (h *Heritage) given(i int) bool {
	for h.is(i, "!") {
		i++
	}
	return h.assigned(i)
}

// target binds what the name or pattern at i gives values to. A member of an
// object is none.
func (h *Heritage) target(i int) {
	for h.is(i, "<") { // "<T>x"
		i = h.angle(i) + 1
	}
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
func (h *Heritage) group(i, around int) {
	c := h.end(i)
	if h.is(i, "(") {
		if h.given(c+1) && !h.typed(i, around) { // "(x) = v"
			h.target(i)
			return
		}
		if h.is(i-1, "for") || h.is(i-1, "await") && h.is(i-2, "for") {
			h.target(i + 1) // "for (x of", "for ((x as T) of"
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
	// A later declarator with its type: "const a = 1, [x]: T = v".
	case h.is(i-1, ",") && h.is(c+1, ":") && h.initialized(c+2):
	case !h.given(c+1) && !h.is(c+1, "of") && !h.is(c+1, "in"), h.typed(i, around):
		return
	// "x[y] = v" sets a member, "if (x) [y] = v" does not, and after a line
	// break it may not: a statement may have ended without ";".
	case h.is(i, "[") && !h.t[i].nl && (h.ident(i-1) && !h.indexableWord(i-1) || h.is(i-1, "]") || h.is(i-1, ")") && !h.t[i-1].head):
		return
	}
	h.target(i)
}

// indexableWord reports that the word at i is one that a "[" after it opens no
// member of, and no property of that name.
func (h *Heritage) indexableWord(i int) bool {
	return indexable[h.t[i].text] && !h.is(i-1, ".") && !h.is(i-1, "?.")
}

// initialized reports that "=" follows the type at i: what it annotates is a
// declarator.
func (h *Heritage) initialized(i int) bool {
	for ; i < len(h.t); i++ {
		switch {
		case h.is(i, "="):
			return true
		case h.is(i, ","), h.is(i, ";"), h.is(i, ")"), h.is(i, "}"), h.is(i, "]"):
			return false
		case h.is(i, "("), h.is(i, "{"), h.is(i, "["):
			i = h.end(i)
		case h.is(i, "<"):
			i = h.angle(i)
		}
	}
	return false
}

// fieldName reports that the name at i, directly in a class body, is that of a
// member and not one that the value of a field assigns.
func (h *Heritage) fieldName(i int) bool {
	p := i - 1
	return p >= 0 && !(h.assigned(p) || h.t[p].kind != tString && valueBefore[h.t[p].text])
}

// declaratorList reports that the "," before the name at i is one of a list of
// declarators.
func (h *Heritage) declaratorList(i int) bool {
	for i--; i >= 0; i-- {
		switch {
		case h.is(i, ")"), h.is(i, "]"), h.is(i, "}"):
			i = h.match[i]
		case h.is(i, "const"), h.is(i, "let"), h.is(i, "var"):
			return true
		case h.is(i, ";"), h.is(i, "{"), h.is(i, "("), h.is(i, "["), h.is(i, "case"):
			return false
		}
	}
	return false
}

// typed reports that what starts at i, inside the bracket at around, is proven to
// stand in a type: on the line of an operator of types, or of the ":" of a
// declared name. After the ":" of a "case", a conditional or a label stands code.
func (h *Heritage) typed(i, around int) bool {
	p := i - 1
	if p < 0 || h.t[i].nl || h.t[p].kind == tString {
		return false
	}
	if typeOperator[h.t[p].text] {
		return true
	}
	if h.is(p, "=>") && h.is(p-1, ")") { // "a: () => T", "a: new (v: V) => T"
		o := h.match[p-1]
		if h.is(o-1, "new") {
			o--
		}
		return h.typed(o, around)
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
	if p < 1 || !(h.ident(p) || h.is(p, "{") || h.is(p, "[")) || h.is(p, "default") {
		return false
	}
	if around >= 0 && h.classes[around] {
		return h.fieldName(p)
	}
	if h.t[p-1].kind == tString {
		return false
	}
	// After "," only a list of parameters or of declarators annotates: in an
	// object literal the ":" starts a value.
	if h.is(p-1, ",") {
		return h.is(around, "(") || h.declaratorList(p)
	}
	return annotated[h.t[p-1].text] || modifiers[h.t[p-1].text]
}

// assignedName reports that the name at i, inside the bracket at around, is what
// an assignment gives a value to.
func (h *Heritage) assignedName(i, around int) bool {
	// A later declarator with its type: "const a = 1, x: T = v".
	if j := i + 1; h.is(i-1, ",") {
		if h.is(j, "!") {
			j++
		}
		if h.is(j, ":") && h.initialized(j+1) {
			return true
		}
	}
	// "import x = require()" is its import.
	if !h.given(i+1) || h.is(i-1, "import") && !h.is(i-2, ".") && !h.t[i].nl {
		return false
	}
	if around >= 0 && h.classes[around] && h.fieldName(i) {
		return false
	}
	return !h.typed(i, around)
}
