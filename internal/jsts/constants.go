package jsts

// ends reports that the value written at i is the whole of it: no member, call
// or operator goes on with it.
func (p *parser) ends(i int) bool {
	j := i + 1
	if j >= len(p.t) || p.is(j, ";") || p.is(j, ",") || p.is(j, "as") || p.is(j, "satisfies") {
		return true
	}
	t := p.t[j]
	return t.line != p.t[i].line && (t.kind != tPunct && t.text != "in" && t.text != "instanceof" || t.text == "}" || t.text == "@")
}

// Constants is the string constants that a module declares at its top level, by
// the name that reads them: "NAME" for a const, "Name.MEMBER" for a member
// of an enum or of an object.
func Constants(src []byte, jsx, typed bool) (out map[string]string) {
	out = map[string]string{}
	defer func() { _ = recover() }() // a spent budget keeps what was read
	toks, _, plain, _ := lex(string(src), jsx, nil)
	n := len(toks)
	p := &parser{t: toks, plain: plain, typed: typed, f: &File{}, budget: budget{baseSteps + parseStepsPerWord*n}, match: make([]int, n), blocks: make([]span, n)}
	p.brackets()
	members := func(open int, name, sep string) {
		p.parts(open, func(from, to int) {
			if v, ok := p.str(to); ok && to == from+2 && p.is(from+1, sep) {
				out[name+"."+p.t[from].text] = v
			}
		})
	}
	for i := 0; i < n; i++ {
		switch {
		case p.is(i, "{") || p.is(i, "(") || p.is(i, "["):
			i = p.end(i)
		case p.is(i, "enum") && p.ident(i+1) && p.is(i+2, "{"):
			members(i+2, p.t[i+1].text, "=")
			i = p.end(i + 2)
		case p.is(i, "const") && p.ident(i+1): // let and var can change
			j := i + 2
			if p.is(j, ":") {
				j = p.typeEnd(j + 1)
			}
			v, str := p.str(j + 1)
			switch {
			case !p.is(j, "="):
			case str && p.ends(j+1):
				out[p.t[i+1].text] = v
			case p.is(j+1, "{"):
				members(j+1, p.t[i+1].text, ":")
				i = p.end(j + 1)
			}
		}
	}
	return out
}
