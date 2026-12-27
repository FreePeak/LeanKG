package jsts

import "strings"

type kind uint8

const (
	tPunct kind = iota
	tIdent
	tString
	tNumber
)

type token struct {
	text string
	line int
	kind kind
	nl   bool // a line break comes before it
	tag  bool // the name of a JSX component element: a use that calls it
}

// lexer turns a source file into the tokens the analyzer reads. Comments, JSX
// text and intrinsic element names are dropped. A template literal is its text
// token followed by each ${} expression in parentheses, and a JSX element is one
// parenthesized group of its component name and its {} expressions.
type lexer struct {
	src  string
	pos  int
	line int
	nl   bool
	jsx  bool
	out  []token
	lost bool // part of the source was not read as what it is
	nest int
	budget
}

// lex returns the tokens of src; lost reports text it could not account for.
func lex(src string, jsx bool) (out []token, lost bool) {
	l := &lexer{src: src, line: 1, jsx: jsx, budget: budget{baseSteps + lexStepsPerByte*len(src)}}
	l.out = make([]token, 0, len(src)/6) // about a token each six bytes: grow once
	for l.pos < len(l.src) {
		l.code(false)
		if l.pos < len(l.src) {
			l.pos++ // a stray closing brace
			l.lost = true
		}
	}
	return l.out, l.lost
}

// enter counts one level of nesting; the caller defers leave.
func (l *lexer) enter() {
	if l.nest++; l.nest > maxNesting {
		panic("jsts: nested too deep")
	}
}

func (l *lexer) leave() { l.nest-- }

func (l *lexer) emit(k kind, text string, line int) {
	l.out = append(l.out, token{kind: k, text: text, line: line, nl: l.nl})
	l.nl = false
}

func (l *lexer) punct(p string) { l.emit(tPunct, p, l.line) }

func (l *lexer) at(s string) bool { return strings.HasPrefix(l.src[l.pos:], s) }

// advance moves to end, counting the line breaks passed.
func (l *lexer) advance(end int) {
	end = min(end, len(l.src))
	l.spend(end - l.pos)
	if n := strings.Count(l.src[l.pos:end], "\n"); n > 0 {
		l.line += n
		l.nl = true
	}
	l.pos = end
}

// space skips blanks and comments.
func (l *lexer) space() {
	for l.pos < len(l.src) {
		switch c := l.src[l.pos]; {
		case c == ' ' || c == '\t' || c == '\r' || c == '\n':
			l.advance(l.pos + 1)
		case l.at("//"):
			start := l.pos
			if i := strings.IndexByte(l.src[l.pos:], '\n'); i >= 0 {
				l.pos += i
			} else {
				l.pos = len(l.src)
			}
			l.spend(l.pos - start)
		case l.at("/*"):
			if i := strings.Index(l.src[l.pos+2:], "*/"); i >= 0 {
				l.advance(l.pos + i + 4)
			} else {
				l.advance(len(l.src))
				l.lost = true
			}
		default:
			return
		}
	}
}

func isIdentStart(c byte) bool {
	return c == '_' || c == '$' || c >= 0x80 || c|0x20 >= 'a' && c|0x20 <= 'z'
}

func isIdentByte(c byte) bool { return isIdentStart(c) || c >= '0' && c <= '9' }

func (l *lexer) word() string {
	start := l.pos
	for l.pos < len(l.src) && isIdentByte(l.src[l.pos]) {
		l.pos++
	}
	return l.src[start:l.pos]
}

var puncts = []string{"...", "===", "!==", "**=", "&&=", "||=", "??=", "?.", "=>", "==", "!=", "<=", "&&", "||", "??", "++", "--", "+=", "-=", "*=", "/=", "%=", "&=", "|=", "^=", "**"}

// code lexes until the end, or, inside braces, until the unmatched "}".
func (l *lexer) code(inBrace bool) {
	depth := 0
	for {
		l.space()
		l.spend(1)
		if l.pos >= len(l.src) {
			return
		}
		c, line := l.src[l.pos], l.line
		switch {
		case isIdentStart(c):
			l.emit(tIdent, l.word(), line)
		case c == '#' && l.pos+1 < len(l.src) && isIdentStart(l.src[l.pos+1]):
			l.pos++
			l.emit(tIdent, "#"+l.word(), line)
		case c >= '0' && c <= '9':
			start := l.pos
			for l.pos < len(l.src) && (isIdentByte(l.src[l.pos]) || l.src[l.pos] == '.') {
				l.pos++
			}
			l.emit(tNumber, l.src[start:l.pos], line)
		case c == '"' || c == '\'':
			l.quoted(c)
		case c == '`':
			l.template()
		case c == '/' && l.valueStart():
			l.regex()
		case c == '<' && l.jsx && l.valueStart() && l.element():
		case c == '{':
			depth++
			l.pos++
			l.punct("{")
		case c == '}':
			if inBrace && depth == 0 {
				return
			}
			depth--
			l.pos++
			l.punct("}")
		default:
			p := l.src[l.pos : l.pos+1]
			for _, m := range puncts {
				if l.at(m) {
					p = m
					break
				}
			}
			l.pos += len(p)
			l.punct(p)
		}
	}
}

// valueStart reports whether an expression may start here, which tells a regular
// expression from a division and a JSX element from a comparison.
func (l *lexer) valueStart() bool {
	if len(l.out) == 0 {
		return true
	}
	t := l.out[len(l.out)-1]
	switch t.kind {
	case tIdent:
		switch t.text {
		case "return", "yield", "default", "await", "case", "else", "typeof", "do", "in", "of":
			return true
		}
		return false
	case tString, tNumber:
		return false
	}
	return t.text != ")" && t.text != "]"
}

func (l *lexer) quoted(q byte) {
	line, i := l.line, l.pos+1
	for i < len(l.src) && l.src[i] != q && l.src[i] != '\n' {
		if l.src[i] == '\\' {
			i++
		}
		i++
	}
	l.lost = l.lost || i >= len(l.src) || l.src[i] != q
	text := l.src[l.pos+1 : min(i, len(l.src))]
	l.advance(i + 1)
	l.emit(tString, text, line)
}

func (l *lexer) template() {
	l.emit(tString, "`", l.line)
	l.pos++
	for l.pos < len(l.src) {
		switch {
		case l.src[l.pos] == '\\':
			l.advance(l.pos + 2)
		case l.src[l.pos] == '`':
			l.pos++
			return
		case l.at("${"):
			l.pos += 2
			l.group()
		default:
			l.advance(l.pos + 1)
		}
	}
	l.lost = true // no closing backtick
}

// group lexes the expression up to the closing brace as "( … )".
func (l *lexer) group() {
	l.enter()
	defer l.leave()
	l.punct("(")
	l.code(true)
	if l.pos < len(l.src) {
		l.pos++
	} else {
		l.lost = true
	}
	l.punct(")")
}

func (l *lexer) regex() {
	class := false
	for i := l.pos + 1; i < len(l.src) && l.src[i] != '\n'; i++ {
		l.spend(1)
		switch l.src[i] {
		case '\\':
			i++
		case '[':
			class = true
		case ']':
			class = false
		case '/':
			if !class {
				l.pos = i + 1
				l.word() // flags
				l.emit(tString, "/", l.line)
				return
			}
		}
	}
	l.pos++
	l.punct("/")
}

// element lexes the JSX element that starts at "<". When the text is not one (a
// generic arrow function, a comparison) nothing is consumed and it returns false.
func (l *lexer) element() bool {
	pos, line, nl, n, lost := l.pos, l.line, l.nl, len(l.out), l.lost
	if l.tryElement() {
		return true
	}
	l.pos, l.line, l.nl, l.out, l.lost = pos, line, nl, l.out[:n], lost
	return false
}

func (l *lexer) jsxName() string {
	start := l.pos
	for l.pos < len(l.src) && (isIdentByte(l.src[l.pos]) || strings.IndexByte(".-:", l.src[l.pos]) >= 0) {
		l.pos++
	}
	l.spend(l.pos - start)
	return l.src[start:l.pos]
}

func (l *lexer) tryElement() bool {
	l.enter()
	defer l.leave()
	l.pos++
	l.punct("(")
	if l.pos < len(l.src) && l.src[l.pos] == '>' { // fragment
		l.pos++
		return l.children()
	}
	if l.pos >= len(l.src) || !isIdentStart(l.src[l.pos]) {
		return false
	}
	line, name := l.line, l.jsxName()
	l.space()
	if l.at(",") || l.at("=") || l.at("extends ") || l.at("|") || l.at("&") || l.at(")") || l.at("(") {
		return false // type parameters or a comparison
	}
	if parts := strings.Split(name, "."); len(parts) > 1 || name[0] >= 'A' && name[0] <= 'Z' {
		for i, p := range parts {
			if i > 0 {
				l.punct(".")
			}
			l.emit(tIdent, p, line)
		}
		l.out[len(l.out)-1].tag = true
	}
	for depth := 0; l.at("<") || depth > 0; l.advance(l.pos + 1) { // <List<Item> …>
		if l.pos >= len(l.src) {
			return false
		}
		switch l.src[l.pos] {
		case '<':
			depth++
		case '>':
			depth--
		}
	}
	for {
		l.space()
		switch {
		case l.at("/>"):
			l.pos += 2
			l.punct(")")
			return true
		case l.at(">"):
			l.pos++
			return l.children()
		case l.at("{"):
			l.pos++
			l.punct(",")
			l.group()
		case l.pos < len(l.src) && isIdentStart(l.src[l.pos]):
			l.jsxName()
			l.space()
			if !l.at("=") {
				continue
			}
			l.pos++
			l.space()
			switch {
			case l.at("{"):
				l.pos++
				l.punct(",")
				l.group()
			case l.at(`"`) || l.at("'"):
				end := strings.IndexByte(l.src[l.pos+1:], l.src[l.pos])
				if end < 0 {
					return false
				}
				l.advance(l.pos + end + 2)
			case l.at("<"):
				l.punct(",")
				if !l.tryElement() {
					return false
				}
			default:
				return false
			}
		default:
			return false
		}
	}
}

func (l *lexer) children() bool {
	for l.pos < len(l.src) {
		switch {
		case l.at("</"):
			end := strings.IndexByte(l.src[l.pos:], '>')
			if end < 0 {
				return false
			}
			l.advance(l.pos + end + 1)
			l.punct(")")
			return true
		case l.at("<"):
			l.punct(",")
			if !l.tryElement() {
				return false
			}
		case l.at("{"):
			l.pos++
			l.punct(",")
			l.group()
		default:
			l.advance(l.pos + 1)
		}
	}
	return false
}
