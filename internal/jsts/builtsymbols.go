package jsts

// A constant of the module that a call or an object builds is a symbol: the
// project's code calls and passes it on by its name.

// constants makes the symbols of one declarator of the module, whose unheld
// variables are those from first on: its value, from "from" to end, is what a
// call or an object builds, or, for an exported constant, is data. An exported
// object is data too: its properties are read in more ways than are walked.
func (p *parser) constants(first, pattern int, name string, from, start, end int, exported bool) {
	built := p.builtValue(start, end)
	if !built && !(exported && p.dataValue(start, end)) {
		return
	}
	names := []string{name}
	if pattern >= 0 {
		names = p.patternNames(pattern)
	}
	for _, n := range names {
		k := p.symbol("constant", n, from, end)
		if k < 0 {
			return
		}
		p.f.Symbols[k].Data = !built || exported && p.is(start, "{")
		p.symbolSpans = append(p.symbolSpans, symbolSpan{span{from, end}, p.module(), k})
		for i := first; i < len(p.unheld); i++ {
			if p.unheld[i].name == n {
				p.unheld[i].sym = k + 1
			}
		}
	}
}

// dataValue reports that the value from i to end is an array or one literal,
// whatever it is cast to.
func (p *parser) dataValue(i, end int) bool {
	if p.is(i, "-") {
		i++
	}
	if i > end || i >= len(p.t) {
		return false
	}
	last := i
	switch {
	case p.is(i, "["):
		last = p.end(i)
	case p.t[i].kind != tString && p.t[i].kind != tNumber && !p.is(i, "true") && !p.is(i, "false"):
		return false
	}
	return last == end || p.is(last+1, "as") || p.is(last+1, "satisfies")
}

// patternNames are the names that the destructuring pattern at open binds.
func (p *parser) patternNames(open int) (out []string) {
	end := p.end(open)
	for i := open + 1; i < end; i++ {
		switch {
		case p.is(i, "="): // a default binds nothing
			i = max(i, p.exprEnd(i+1))
		case p.ident(i) && !p.is(i+1, ":") && (p.is(i-1, "{") || p.is(i-1, "[") || p.is(i-1, ",") || p.is(i-1, ":") || p.is(i-1, "...")):
			out = append(out, p.t[i].text)
		}
	}
	return out
}

// builtValue reports that the value from i to end is built: by a call, "new" or
// a tagged template, or is an object.
func (p *parser) builtValue(i, end int) bool {
	for p.is(i, "await") {
		i++
	}
	if p.is(i, "new") || p.is(i, "{") {
		return true
	}
	// What "as T" and "satisfies T" are written after is the value.
	for k := i; k <= end && k < len(p.t); k++ {
		switch {
		case p.template(k) && (k == end || p.substitutions(k) == end): // css`…`
			return p.ident(k-1) && !reserved[p.t[k-1].text] || p.is(k-1, ")") || p.is(k-1, ">")
		case p.is(k, "as") || p.is(k, "satisfies"):
			end = k - 1
		case p.is(k, "(") || p.is(k, "[") || p.is(k, "{"):
			k = p.end(k)
		}
	}
	for p.is(end, "!") {
		end--
	}
	if !p.is(end, ")") || p.match[end] <= i {
		return false
	}
	switch k := p.match[end] - 1; {
	case p.is(k, ")") || p.is(k, "]") || p.is(k, ">") || p.is(k, "?."):
		return true
	default:
		return p.ident(k) && !reserved[p.t[k].text]
	}
}
