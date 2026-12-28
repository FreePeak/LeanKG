package jsts

// Where the tokens stand that the passes over the objects of a file look for, so
// that none of them walks the whole file for a few of its tokens. brackets
// collects them on its way.

import "slices"

type marks struct {
	decls []int // const, let, var, class and function
	this  []int
	ofUse []int // "of" and "use", called as a member
	// objects is the first token of each value that may give an object: of a
	// return, or of an arrow without a block.
	objects []int
	// writes is what gives a value: an assignment, delete, for, Object, Reflect.
	writes []int
}

func (m *marks) reset() {
	*m = marks{m.decls[:0], m.this[:0], m.ofUse[:0], m.objects[:0], m.writes[:0]}
}

// note marks the token i, whose bracket partners are known.
func (p *parser) note(i int) {
	t, m := &p.t[i], &p.marks
	switch t.kind {
	case tPunct:
		if t.text == "=>" {
			if v := i + 1; p.is(v, "(") && p.is(v+1, "{") || p.ident(v) && p.ofCall(v) {
				m.objects = append(m.objects, v)
			}
		} else if t.text[len(t.text)-1] == '=' && assigns[t.text] {
			m.writes = append(m.writes, i)
		}
	case tIdent:
		switch t.text {
		case "const", "let", "var", "class", "function":
			m.decls = append(m.decls, i)
		case "this":
			m.this = append(m.this, i)
		case "of", "use":
			if p.is(i-1, ".") && p.is(i+1, "(") {
				m.ofUse = append(m.ofUse, i)
			}
		case "return":
			if v := i + 1; v < len(p.t) && !p.t[v].nl && !p.is(i-1, ".") && p.objectShape(v) {
				m.objects = append(m.objects, v)
			}
		case "delete", "for", "Object", "Reflect":
			m.writes = append(m.writes, i)
		}
	}
}

// ofCall reports that the name chain at v is a call "X.of(…)".
func (p *parser) ofCall(v int) bool {
	last := p.chainEnd(v)
	return last != v && p.t[last].text == "of" && p.is(last+1, "(")
}

// objectShape reports that the value at v is written as literal reads an object:
// in place, given to "X.of", or by a name alone.
func (p *parser) objectShape(v int) bool {
	switch {
	case p.is(v, "{"), p.is(v, "(") && p.is(v+1, "{"):
		return true
	case !p.ident(v):
		return false
	}
	switch p.t[v].text {
	case "null", "undefined", "true", "false":
		return false
	}
	return p.ofCall(v) || p.chainEnd(v) == v && p.whole(v)
}

// mayReturnObject reports that a value from from to to may be the object of a
// return of b. It is false only when literal would refuse every one of them and
// record nothing; b is the zero fnBody before the body is known.
func (p *parser) mayReturnObject(from, to int, b *fnBody) bool {
	k, _ := slices.BinarySearch(p.marks.objects, from)
	for ; k < len(p.marks.objects) && p.marks.objects[k] <= to; k++ {
		v := p.marks.objects[k]
		if b == nil || !p.ident(v) || p.ofCall(v) {
			return true
		}
		// A name alone gives an object only as a constant of the body.
		if c, ok := p.constOf(v, *b); ok {
			j := c + 2
			if p.is(j, ":") {
				j = p.typeEnd(j + 1)
			}
			if p.is(j, "=") && p.objectShape(j+1) {
				return true
			}
		}
	}
	return false
}
