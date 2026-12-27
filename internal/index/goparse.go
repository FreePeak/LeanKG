package index

import (
	"bytes"
	"errors"
	"go/ast"
	"go/parser"
	"go/scanner"
	"go/token"
	"slices"
	"strings"
)

// elidedType is the parser's error for a composite literal that leaves its type
// out where the toolchain LeanKG is built with still wants it.
const elidedType = "expected operand, found '{'"

// parseGo is parser.ParseFile, also reading syntax newer than the build's Go
// version: a method with type parameters (the parser reports it but builds the
// whole tree) and a composite literal without its type, which is parsed again
// with "_" written before the brace. Lines do not move. A non-nil error leaves
// a partial tree, as ParseFile does.
func parseGo(src []byte) (*token.FileSet, *ast.File, error) {
	for range 8 { // a repair can uncover the next literal behind it
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, "", src, parser.SkipObjectResolution|parser.AllErrors)
		var list scanner.ErrorList
		if !errors.As(err, &list) {
			return fset, f, err
		}
		var at []int
		for _, e := range list {
			if e.Msg == elidedType && canElide(src[:e.Pos.Offset]) {
				at = append(at, e.Pos.Offset)
			}
		}
		if len(at) == 0 {
			if !slices.ContainsFunc(list, func(e *scanner.Error) bool {
				return !strings.HasSuffix(e.Msg, "method must have no type parameters")
			}) {
				err = nil
			}
			return fset, f, err
		}
		slices.Sort(at)
		for _, o := range slices.Backward(slices.Compact(at)) {
			src = slices.Insert(slices.Clone(src), o, '_')
		}
	}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "", src, parser.SkipObjectResolution|parser.AllErrors)
	return fset, f, err
}

// canElide reports whether a brace after before can open a literal whose type
// was left out. The parser's recovery reports the same error at braces that
// cannot (a struct type's, further down), which must not be written to.
func canElide(before []byte) bool {
	before = bytes.TrimRight(before, " \t\r\n")
	n := len(before)
	return n > 0 && (strings.IndexByte("(,=:[{&", before[n-1]) >= 0 || bytes.HasSuffix(before, []byte("return")))
}
