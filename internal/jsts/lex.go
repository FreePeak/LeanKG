package jsts

import "strings"

type kind uint8

const (
	tPunct kind = iota
	tIdent
	tString
	tNumber
)

// A token is one of hundreds of thousands held for a file, so its line is narrow.
type token struct {
	text string
	line int32
	kind kind
	nl   bool // a line break comes before it
	tag  bool // the name of a JSX component element: a use that calls it
	head bool // a ")" that closes the head of an if, a loop or a with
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
	// heads tells, for each "(" of the code now open, whether a statement head
	// starts there.
	heads []bool
	attrs []attr
	// plain is, by token, the text of each template without a substitution.
	plain map[int]string
	budget
}

// attr is a JSX attribute of a component element whose value is an expression.
// substituted marks, in lexer.plain, the text of a template with substitutions:
// no other text of a template starts with it.
const substituted = "`"

type attr struct {
	group, tag int // tokens: the "(" around the value, the component's name
	name       string
}

// lex returns the tokens of src and the JSX attributes of its components; lost
// reports text it could not account for.
// The tokens are written into buf when it is large enough.
func lex(src string, jsx bool, buf []token) (out []token, attrs []attr, plain map[int]string, lost bool) {
	l := &lexer{src: src, line: 1, jsx: jsx, budget: budget{baseSteps + lexStepsPerByte*len(src)}}
	// About a token each six bytes, two in minified text: grow once.
	size := len(src) / 6
	if len(src) > 1<<16 && strings.Count(src, "\n") < len(src)/200 {
		size = len(src) * 3 / 5
	}
	l.out = sized(buf, min(size, maxTokens))[:0]
	for l.pos < len(l.src) {
		l.code(false)
		if l.pos < len(l.src) {
			l.pos++ // a stray closing brace
			l.lost = true
		}
	}
	return l.out, l.attrs, l.plain, l.lost
}

// enter counts one level of nesting; the caller defers leave.
func (l *lexer) enter() {
	if l.nest++; l.nest > maxNesting {
		panic("jsts: nested too deep")
	}
}

func (l *lexer) leave() { l.nest-- }

func (l *lexer) emit(k kind, text string, line int) {
	bound(len(l.out)+1, maxTokens)
	l.out = append(l.out, token{kind: k, text: text, line: int32(line), nl: l.nl})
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
			head := l.statementHead(p)
			l.pos += len(p)
			l.punct(p)
			l.out[len(l.out)-1].head = head
		}
	}
}

// statementHead keeps heads as the punctuation p is read, and reports whether p
// is the ")" that closes the head of a statement.
func (l *lexer) statementHead(p string) bool {
	switch p {
	case "(":
		k := len(l.out) - 1
		if k > 0 && l.out[k].text == "await" && l.out[k-1].text == "for" {
			k--
		}
		head := false
		if k >= 0 && l.out[k].kind == tIdent && !l.property(k) {
			switch l.out[k].text {
			case "if", "while", "for", "with":
				head = true
			}
		}
		l.heads = append(l.heads, head)
	case ")":
		if n := len(l.heads); n > 0 {
			head := l.heads[n-1]
			l.heads = l.heads[:n-1]
			return head
		}
	}
	return false
}

// property reports that the word at k is the name after a dot.
func (l *lexer) property(k int) bool {
	return k > 0 && l.out[k-1].kind == tPunct && (l.out[k-1].text == "." || l.out[k-1].text == "?.")
}

// valueStart reports whether an expression may start here, which tells a regular
// expression from a division and a JSX element from a comparison.
func (l *lexer) valueStart() bool { return l.valueAfter(len(l.out) - 1) }

// valueAfter reports whether an expression may start after token k.
func (l *lexer) valueAfter(k int) bool {
	// "!" is a prefix, unless it follows a value on its line: "x! / 2".
	j := k
	for j >= 0 && l.out[j].kind == tPunct && l.out[j].text == "!" && !l.out[j].nl {
		j--
	}
	l.spend(k - j)
	if j < 0 {
		return true
	}
	t := l.out[j]
	switch t.kind {
	case tIdent:
		switch t.text {
		case "return", "yield", "default", "await", "case", "else", "typeof", "do", "in", "of":
			return !l.property(j)
		}
		return false
	case tString, tNumber:
		return false
	}
	switch t.text {
	case ")":
		return t.head // after any other ")" it is a division
	case "]", "++", "--":
		return false
	}
	return true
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
	at, start, whole := len(l.out)-1, l.pos+1, true
	l.pos++
	for l.pos < len(l.src) {
		switch {
		case l.src[l.pos] == '\\':
			l.advance(l.pos + 2)
		case l.src[l.pos] == '`':
			if whole && at >= 0 {
				if l.plain == nil {
					l.plain = map[int]string{}
				}
				l.plain[at] = l.src[start:l.pos]
			}
			if !whole && at >= 0 {
				if l.plain == nil {
					l.plain = map[int]string{}
				}
				l.plain[at] = l.src[start-1 : l.pos] // with its "`": no copy
			}
			l.pos++
			return
		case l.at("${"):
			whole = false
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
	pos, line, nl, n, lost, heads, attrs := l.pos, l.line, l.nl, len(l.out), l.lost, len(l.heads), len(l.attrs)
	if l.tryElement() {
		return true
	}
	l.pos, l.line, l.nl, l.out, l.lost = pos, line, nl, l.out[:n], lost
	l.heads = l.heads[:min(heads, len(l.heads))]
	l.attrs = l.attrs[:attrs]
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
	tag := -1
	if parts := strings.Split(name, "."); len(parts) > 1 || name[0] >= 'A' && name[0] <= 'Z' {
		for i, p := range parts {
			if i > 0 {
				l.punct(".")
			}
			l.emit(tIdent, p, line)
		}
		tag = len(l.out) - 1
		l.out[tag].tag = true
	}
	from, line0 := l.pos, l.line
	for depth := 0; l.at("<") || depth > 0; l.advance(l.pos + 1) { // <List<Item> …>
		if l.pos >= len(l.src) {
			return false
		}
		switch l.src[l.pos] {
		case '<':
			depth++
		case '>':
			depth--
		case '=':
			if l.at("=>") {
				l.advance(l.pos + 1)
			}
		}
	}
	if tag >= 0 && l.pos > from { // its types are read like any others
		src, end, last := l.src, l.pos, l.line
		l.src, l.pos, l.line = l.src[:end], from, line0
		l.code(false)
		l.src, l.pos, l.line = src, end, last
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
		case l.at("{"): // {...spread}
			l.pos++
			l.punct(",")
			if tag >= 0 {
				l.attrs = append(l.attrs, attr{len(l.out), tag, "..."})
			}
			l.group()
		case l.pos < len(l.src) && isIdentStart(l.src[l.pos]):
			key := l.jsxName()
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
				if tag >= 0 {
					l.attrs = append(l.attrs, attr{len(l.out), tag, key})
				}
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
