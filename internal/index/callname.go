package index

import (
	"bytes"
	"path"
	"slices"
	"strings"
)

// CalledName is a name as a call spells it. Name is an Objective-C selector when
// it holds a colon.
type CalledName struct {
	Name        string
	Constructor bool // the name of a type, called to make one
}

// NameFamily is the group of languages that can call what path declares, "" for
// a language whose calls are found another way.
func NameFamily(file string) string {
	switch path.Ext(file) {
	case ".java", ".kt", ".kts":
		return "jvm"
	case ".swift", ".m", ".mm", ".h":
		return "apple"
	case ".dart":
		return "dart"
	}
	return ""
}

// CallLines is the lines of a Java, Kotlin, Swift, Objective-C or Dart source
// that run one of names, or may: a call, a trailing closure, a method
// reference, a function passed on as a value, a message or a selector. A
// declaration, a comment and a string are none, an interpolated expression is
// code. The lines are sorted and each is listed once.
func CallLines(file string, src []byte, names []CalledName) []int {
	if !slices.ContainsFunc(names, func(n CalledName) bool {
		first, _, _ := strings.Cut(n.Name, ":")
		return bytes.Contains(src, []byte(first))
	}) {
		return nil
	}
	s := callScan{code: codeOnly(file, src), ext: path.Ext(file)}
	var lines []int
	for _, n := range names {
		first, _, _ := strings.Cut(n.Name, ":")
		if first == "" {
			continue
		}
		for from := 0; ; {
			i := bytes.Index(s.code[from:], []byte(first))
			if i < 0 {
				break
			}
			at := from + i
			from = at + len(first)
			if at > 0 && identByte(s.code[at-1]) || from < len(s.code) && identByte(s.code[from]) {
				continue
			}
			if s.runs(at, from, n) {
				lines = append(lines, 1+bytes.Count(s.code[:at], []byte("\n")))
			}
		}
	}
	slices.Sort(lines)
	return slices.Compact(lines)
}

func identByte(b byte) bool {
	return b == '_' || b == '$' || b >= 0x80 || b >= '0' && b <= '9' || b|0x20 >= 'a' && b|0x20 <= 'z'
}

// callScan reads the uses of a name in a source that holds code only.
type callScan struct {
	code []byte
	ext  string
}

// The words that make the name after them a declaration, and those a call may
// follow where a word before a name is otherwise its type.
var (
	declaringWords = map[string]bool{
		"fun": true, "func": true, "class": true, "struct": true, "enum": true, "interface": true,
		"object": true, "protocol": true, "trait": true, "mixin": true, "extension": true,
		"typealias": true, "typedef": true, "var": true, "val": true, "let": true, "record": true,
	}
	leadingWords = map[string]bool{
		"return": true, "new": true, "await": true, "yield": true, "throw": true, "else": true,
		"in": true, "case": true, "assert": true, "do": true, "const": true, "and": true, "or": true,
	}
)

// back is what stands before offset at: the last byte that is no space, 0 at
// the start, its offset, the word it ends if any, and whether space follows it.
func (s callScan) back(at int) (last byte, i int, word string, spaced bool) {
	i = at - 1
	for i >= 0 && isSpace(s.code[i]) {
		i--
	}
	if i < 0 {
		return 0, -1, "", at > 0
	}
	j := i
	for j >= 0 && identByte(s.code[j]) {
		j--
	}
	return s.code[i], i, string(s.code[j+1 : i+1]), i < at-1
}

// next is the offset of the first byte at or after i that is no space, and that
// byte, 0 at the end.
func (s callScan) next(i int) (int, byte) {
	for i < len(s.code) && isSpace(s.code[i]) {
		i++
	}
	if i == len(s.code) {
		return i, 0
	}
	return i, s.code[i]
}

func isSpace(b byte) bool { return b == ' ' || b == '\t' || b == '\r' || b == '\n' }

// afterTypeArgs skips the type arguments that open at i, or returns i.
func (s callScan) afterTypeArgs(i int) int {
	j, c := s.next(i)
	if c != '<' {
		return i
	}
	for depth := 0; j < len(s.code); j++ {
		switch s.code[j] {
		case '<':
			depth++
		case '>':
			if depth--; depth == 0 {
				return j + 1
			}
		case ';', '{', '}', '=', '&', '|', '(', ')':
			return i // a comparison
		}
	}
	return i
}

// closing is the offset after the bracket that closes the one at i.
func (s callScan) closing(i int) int {
	for depth := 0; i < len(s.code); i++ {
		switch s.code[i] {
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			if depth--; depth == 0 {
				return i + 1
			}
		}
	}
	return i
}

// runs reports whether the name n at code[at:end] is run there, or may be.
func (s callScan) runs(at, end int, n CalledName) bool {
	line := bytes.TrimLeft(s.code[bytes.LastIndexByte(s.code[:at], '\n')+1:at], " \t")
	for _, head := range []string{"import ", "package ", "#import", "#include"} {
		if bytes.HasPrefix(line, []byte(head)) {
			return false
		}
	}
	last, i, word, spaced := s.back(at)
	objc := s.ext == ".m" || s.ext == ".mm" || s.ext == ".h"
	switch {
	case declaringWords[word] || last == '@':
		return false
	case objc && len(line) > 0 && (line[0] == '-' || line[0] == '+') && bytes.HasPrefix(bytes.TrimLeft(line[1:], " \t"), []byte("(")):
		return false // a method's declaration
	case s.ext == ".swift" && word == "case":
		return false // an enum case's declaration
	case (s.ext == ".kt" || s.ext == ".kts") && last == '.' && extensionDecl(line):
		return false
	}
	after, c := s.next(s.afterTypeArgs(end))
	if _, rest, keyword := strings.Cut(n.Name, ":"); keyword {
		if !objc {
			return c == '(' // Swift calls a selector by its first part
		}
		if c != ':' {
			return false
		}
		return s.hasParts(after+1, rest)
	}
	if last == ':' && i > 0 && s.code[i-1] == ':' {
		return true // a method reference
	}
	// Where the name starts a statement, or follows an annotation.
	starts := last == 0 || last == '{' || last == '}' || last == ';' || last == ')'
	typed := s.ext == ".java" || s.ext == ".dart" || objc
	switch {
	case c == '(':
		if s.ext == ".swift" && s.binds(after+1) {
			return false // a pattern: case .name(let value)
		}
		if typed && s.afterType(i, last, word, spaced) {
			return false // a declaration, its type before it
		}
		if (s.ext == ".java" || s.ext == ".dart") && (starts || word == "const" && s.startsStatement(i-len(word)+1)) {
			// A declaration without a type: a body follows its parameters.
			then, b := s.next(s.closing(after))
			rest := s.code[then:]
			body := b == '{' || bytes.HasPrefix(rest, []byte("=>")) || bytes.HasPrefix(rest, []byte("async")) ||
				bytes.HasPrefix(rest, []byte("throws")) || s.ext == ".dart" && (b == ':' || word == "const" && b == ';')
			// Or, in Dart, they name the fields they set.
			params := s.code[after:then]
			sets := s.ext == ".dart" && (bytes.Contains(params, []byte("this.")) || bytes.Contains(params, []byte("super.")))
			return !body && !sets
		}
		return true
	case c == '{' && (s.ext == ".swift" || s.ext == ".kt" || s.ext == ".kts"):
		return !n.Constructor && (last == '.' || last == 0 || strings.IndexByte("{}=(,;)", last) >= 0 || word == "return")
	case n.Constructor:
		return s.ext == ".swift" && bytes.HasPrefix(s.code[after:], []byte(".init"))
	case objc && last == '.':
		return c != '=' // dot syntax runs the getter
	case objc && c == ']':
		return spaced && (identByte(last) || last == ']' || last == ')')
	case objc && c == ')':
		return bytes.Contains(line, []byte("@selector("))
	case s.ext == ".swift" || s.ext == ".dart":
		// A function passed on as a value. A dot with nothing before it names a
		// member of the expected type, such as an enum case.
		if last == '.' && (i < 1 || !identByte(s.code[i-1]) && !strings.ContainsRune(")]?!", rune(s.code[i-1]))) {
			return false
		}
		ends := c == ',' || c == ')' || c == ';' || c == ']' || c == '}' || bytes.IndexByte(s.code[end:after], '\n') >= 0
		return ends && (last == '.' || last == ':' || last == '(' || last == ',' || last == '=' || last == '[' ||
			last == '>' && i > 0 && s.code[i-1] == '=')
	}
	return false
}

// hasParts reports whether the parts of a selector after its first follow in the
// message that opens before i, in order and outside the brackets of an argument.
func (s callScan) hasParts(i int, rest string) bool {
	for depth := 0; rest != "" && i < len(s.code); i++ {
		switch s.code[i] {
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			depth--
		case ';':
			if depth <= 0 {
				return false
			}
		case ':':
			part, more, _ := strings.Cut(rest, ":")
			if depth == 0 && bytes.HasSuffix(s.code[:i], []byte(part)) && !identByte(s.code[i-len(part)-1]) {
				rest = more
			}
		}
		if depth < 0 {
			return false
		}
	}
	return rest == ""
}

// binds reports whether the arguments that open before i start with a binding.
func (s callScan) binds(i int) bool {
	at, _ := s.next(i)
	return bytes.HasPrefix(s.code[at:], []byte("let ")) || bytes.HasPrefix(s.code[at:], []byte("var "))
}

// startsStatement reports whether nothing of the same statement is before at.
func (s callScan) startsStatement(at int) bool {
	last, _, _, _ := s.back(at)
	return last == 0 || last == '{' || last == '}' || last == ';'
}

// afterType reports whether what stands before a name is a type, so that the
// name declares. i is the offset of last.
func (s callScan) afterType(i int, last byte, word string, spaced bool) bool {
	if word != "" {
		return !leadingWords[word]
	}
	if i < 1 {
		return false
	}
	before := s.code[i-1]
	switch last {
	case '>': // List<T> name, not a => name, p->name or a > name
		return spaced && !isSpace(before) && before != '=' && before != '-'
	case ']':
		return spaced && before == '['
	case '?': // String? name, not a ? name
		return spaced && (identByte(before) || before == '>')
	case '*': // NSString *name at the start of a line
		start := bytes.LastIndexByte(s.code[:i], '\n') + 1
		return !spaced && isSpace(before) && start < i && !isSpace(s.code[start])
	}
	return false
}

// extensionDecl reports a Kotlin line whose text up to a name's dot declares an
// extension function, as in "fun List<T>.name".
func extensionDecl(line []byte) bool {
	i := bytes.Index(line, []byte("fun "))
	return i >= 0 && (i == 0 || !identByte(line[i-1])) && !bytes.ContainsAny(line[i:], "=({")
}
