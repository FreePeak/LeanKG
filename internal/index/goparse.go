package index

import (
	"bytes"
	"context"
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
	for range 1024 { // each pass may repair only one literal of a function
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
	for {
		code := bytes.TrimRight(before, " \t\r\n")
		ran := bytes.IndexByte(before[len(code):], '\n') >= 0 // code ends its line
		line := bytes.LastIndexByte(code, '\n') + 1
		if i := bytes.LastIndex(code[line:], []byte("//")); ran && i >= 0 {
			before = code[:line+i] // a comment between the separator and the brace
			continue
		}
		n := len(code)
		return n > 0 && (strings.IndexByte("(,=:[{&", code[n-1]) >= 0 || bytes.HasSuffix(code, []byte("return")))
	}
}

// goPartial is goDefinitions' reading of a file the parser rejects.
type goPartial struct {
	defs    []indexDef
	seeds   [][]goSeed
	imports map[string]string
	bare    bareImports
	decls   goDecls
	pkg     string
}

// merge completes the tree's definitions with those only the regex tier found
// (the parser's recovery drops declarations). After an error the tree's ends are
// not to be trusted: a definition takes the regex tier's end when that tier found
// it too, else it ends before the next added one, and either way it keeps only
// the uses inside its lines. The added ones are unseeded, so their calls come
// from their text as in the regex tier.
func (p *goPartial) merge(ctx context.Context, rel string, src []byte, lines []string, regex []indexDef) (fileElements, error) {
	held, ends := map[string]bool{}, map[int]int{}
	for _, d := range p.defs {
		held[d.Owner+"."+d.Name] = true
	}
	defs, seeds := p.defs, p.seeds
	parsed := len(defs)
	for _, r := range regex {
		ends[r.StartLine] = r.EndLine
		if !held[r.Owner+"."+r.Name] {
			defs, seeds = append(defs, r), append(seeds, nil)
		}
	}
	for i := range parsed {
		d := &defs[i]
		if end, ok := ends[d.StartLine]; ok && !d.Spec {
			d.EndLine = end
		} else {
			for _, r := range defs[parsed:] {
				if d.StartLine < r.StartLine && d.EndLine >= r.StartLine {
					d.EndLine = r.StartLine - 1
				}
			}
		}
		// Cloned: the specs of one declaration share their list.
		seeds[i] = slices.DeleteFunc(slices.Clone(seeds[i]), func(s goSeed) bool { return s.Line < d.StartLine || s.Line > d.EndLine })
	}
	fe, err := finishDefinitions(ctx, rel, src, lines, "go", defs, p.imports, seeds)
	for i := parsed; i < len(fe.elements); i++ {
		fe.elements[i].seeded = false
	}
	fe.bareImports, fe.decls = p.bare, p.decls
	fe.setPackage(p.pkg)
	return fe, err
}
