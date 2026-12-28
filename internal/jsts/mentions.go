package jsts

import (
	"bytes"
	"slices"
)

// What can be told of a file from its tokens, without analysing it.

// Code is the tokens of one file.
type Code struct{ t []token }

// ReadCode lexes src; ok is false when part of it was not read as what it is.
func ReadCode(src string, jsx bool) (c Code, ok bool) {
	defer func() {
		if recover() != nil {
			c, ok = Code{}, false
		}
	}()
	out, _, _, lost := lex(src, jsx, nil)
	return Code{out}, !lost
}

func (c Code) text(i int) string {
	if i < 0 || i >= len(c.t) || c.t[i].kind == tString {
		return ""
	}
	return c.t[i].text
}

var declaring = []string{"function", "const", "let", "var", "class", "interface", "type", "enum", "namespace"}

// declares reports that token i is the name of a declaration.
func (c Code) declares(i int) bool {
	prev := c.text(i - 1)
	return slices.Contains(declaring, prev) || prev == "*" && c.text(i-2) == "function"
}

// imports reports that token i only names what is imported or exported under
// its own name.
func (c Code) imports(i int) bool {
	return c.clause(i) && c.text(i+1) != "as" && c.text(i-1) != "as"
}

// Mentions is the lines where one of names is code that may name it: no
// comment, no JSX text, no string but a computed member, and no declaration of
// its own.
func (c Code) Mentions(names map[string]bool) (lines []int) {
	for i, t := range c.t {
		computed := t.kind == tString && c.text(i-1) == "["
		if word := t.text; (computed || t.kind == tIdent && !c.declares(i) && !c.imports(i)) && names[word] && (word != "default" || c.text(i-1) == ".") {
			lines = append(lines, int(t.line))
		}
	}
	return slices.Compact(lines)
}

// clause reports that token i is a name in the braces of an import or export.
func (c Code) clause(i int) bool {
	j := i - 1
	for j >= 0 && (c.t[j].kind == tIdent || c.text(j) == ",") {
		if w := c.text(j); w == "const" || w == "return" {
			return false
		}
		j--
	}
	if c.text(j) != "{" {
		return false
	}
	switch c.text(j - 1) {
	case "import", "export":
		return true
	case "type", ",":
		return c.text(j-2) == "import" || c.text(j-2) == "export" || c.text(j-3) == "import"
	}
	return false
}

// PassedOn reports that name is used as a value somewhere, so that code which
// does not import it can hold it: anything but a call, a declaration, its own
// import or export, a property key or typeof. An import or export under another
// name, and a default declaration, count. member also allows "name.x", as of
// the name of a namespace.
func (c Code) PassedOn(name string, member bool) bool {
	for i, t := range c.t {
		if t.kind != tIdent || t.text != name {
			continue
		}
		prev, next := c.text(i-1), c.text(i+1)
		switch {
		case c.declares(i):
			if c.text(i-2) == "default" || c.text(i-3) == "default" {
				return true
			}
		case t.tag || next == "(" || prev == "new" || prev == "typeof":
		case member && (next == "." || next == "?." || prev == "as" && c.text(i-2) == "*"):
		case next == ":" && (prev == "{" || prev == ","):
		case c.clause(i) && next != "as" && prev != "as":
		default:
			return true
		}
	}
	return false
}

// Declared is how name is declared at the top or inside a function: the keyword,
// "" for none, and whether the file exports it.
func (c Code) Declared(name string) (keyword string, exported bool) {
	for i, t := range c.t {
		if t.kind != tIdent || t.text != name {
			continue
		}
		if c.declares(i) {
			keyword = c.text(i - 1)
			for j := i - 2; j >= i-5; j-- {
				exported = exported || c.text(j) == "export"
			}
		} else {
			exported = exported || c.clause(i) && c.exportClause(i) || c.text(i-1) == "default" || c.text(i-1) == "=" && c.text(i-2) == "export"
		}
	}
	return keyword, exported
}

func (c Code) exportClause(i int) bool {
	for j := i - 1; j >= 0; j-- {
		switch c.text(j) {
		case "export":
			return true
		case "import":
			return false
		}
	}
	return false
}

// Namespaces is the names that "* as name" binds to the module spec.
func (c Code) Namespaces(spec string) (names []string) {
	for i, t := range c.t {
		if t.kind == tString && t.text == spec && c.text(i-1) == "from" && c.text(i-3) == "as" && c.text(i-4) == "*" {
			names = append(names, c.text(i-2))
		}
	}
	return names
}

// HandsOnLazy reports that a dynamic import or require of spec is used other
// than by taking members of it at once.
func (c Code) HandsOnLazy(spec string) bool {
	for i, t := range c.t {
		if t.kind != tString || t.text != spec || c.text(i-1) != "(" || c.text(i-2) != "import" && c.text(i-2) != "require" {
			continue
		}
		j := i - 3
		if c.text(j) == "await" {
			j--
		}
		destructured := c.text(j) == "=" && c.text(j-1) == "}"
		member := c.text(i+1) == ")" && (c.text(i+2) == "." || c.text(i+2) == ")" && c.text(i+3) == ".")
		if !destructured && !member && c.text(i-3) != "typeof" {
			return true
		}
	}
	return false
}

// Specifiers is the module names src may import from, found in its bytes: one
// in a comment is taken too. passes reports that it may export what it imports.
func Specifiers(src []byte) (specs []string, passes bool) {
	for _, key := range [][]byte{[]byte("from"), []byte("import"), []byte("require")} {
		for at := 0; ; {
			i := bytes.Index(src[at:], key)
			if i < 0 {
				break
			}
			at += i + len(key)
			rest := bytes.TrimLeft(src[at:], " \t\r\n(")
			if len(rest) < 2 || rest[0] != '"' && rest[0] != '\'' {
				continue
			}
			if end := bytes.IndexByte(rest[1:], rest[0]); end > 0 && end < 200 {
				specs = append(specs, string(rest[1:1+end]))
			}
		}
	}
	for _, key := range []string{"export *", "export {", "export type {", "export type *", "export{"} {
		passes = passes || bytes.Contains(src, []byte(key))
	}
	return specs, passes
}
