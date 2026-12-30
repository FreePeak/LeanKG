package jsts

import "bytes"

// Variable is a variable of the module and the lines its declaration has to
// itself: every token of them is one of the declaration.
type Variable struct {
	Name       string
	Start, End int
}

// Holder is the variable of the module whose declaration holds all of lines, ""
// when none is certain to.
func (f *File) Holder(lines []int) string {
	if f.Incomplete {
		return ""
	}
	for _, v := range f.Variables {
		if len(lines) > 0 && v.Start <= lines[0] && lines[len(lines)-1] <= v.End {
			return v.Name
		}
	}
	return ""
}

// The punctuation that carries an expression over a line break: after a line it
// ends, and before a line it starts.
var (
	carriesOn = words(". ?. && || ?? ? : + - * / | & = => == === != !== ** ( [ ,")
	leadsOn   = words(". ?. && || ?? ? : + - * / | & = == === != !== **")
)

// holds records the variable declared from token from, its name at at, whose
// value ends at end.
func (p *parser) holds(name string, from, at, end int) {
	if p.is(end+1, ";") || p.is(end+1, ",") {
		end++
	}
	if from < 0 || end >= len(p.t) || p.oddBreaks {
		return
	}
	v := Variable{name, int(p.t[from].line), int(p.t[end].line)}
	if from > 0 && int(p.t[from-1].line) == v.Start {
		v.Start++
	}
	if end+1 < len(p.t) && int(p.t[end+1].line) == v.End {
		v.End--
	}
	if v.Start <= v.End && p.certainEnd(at, end) {
		p.f.Variables = append(p.f.Variables, v)
	}
}

// oddBreaks reports a line break of the language that the lexer does not count,
// which may end a declaration unseen.
func oddBreaks(src []byte) bool {
	return bytes.Count(src, []byte("\r")) != bytes.Count(src, []byte("\r\n")) || bytes.ContainsAny(src, "\u2028\u2029")
}

// certainEnd reports that the tokens from from to to are one statement: each
// line break outside brackets is one an expression cannot end at. A declaration
// read past a break that may end it (a "!" or "++" before it, no semicolon)
// is not certain.
func (p *parser) certainEnd(from, to int) bool {
	for k := from + 1; k <= to; k++ {
		p.spend(1)
		t := p.t[k]
		prev := p.t[k-1]
		if t.nl && !(prev.kind == tPunct && carriesOn[prev.text]) && !(t.kind == tPunct && leadsOn[t.text]) {
			return false
		}
		if t.kind == tPunct && (t.text == "(" || t.text == "[" || t.text == "{") {
			if p.match[k] < k {
				return false
			}
			k = p.match[k]
		}
	}
	return true
}
