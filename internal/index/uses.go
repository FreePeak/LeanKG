package index

import (
	"go/ast"
	"go/parser"
	"go/token"

	"github.com/FreePeak/LeanKG/internal/store"
)

// GoUse is one use of a name that needs resolving.
type GoUse = store.GoUse

// GoUses reads a Go file's uses as the indexer seeds them, so a reader can tell
// which of them made no edge.
func GoUses(src []byte) ([]GoUse, error) {
	_, seeds, imports, bare, _, _, err := goDefinitions(src)
	if err != nil {
		return nil, err
	}
	return goUses(seeds, imports, bare), nil
}

func goUses(seeds [][]goSeed, imports map[string]string, bare bareImports) []GoUse {
	var out []GoUse
	for _, list := range append(seeds[:len(seeds):len(seeds)], bare.uses) {
		for _, s := range list {
			out = append(out, GoUse{Name: s.Name, Import: imports[s.Alias], Method: s.Kind == "method", Call: s.Call, Line: s.Line})
		}
	}
	return out
}

// EmbeddedTypes is the types a struct declaration embeds, as "T" or "pkg.T".
// src is one type declaration, with or without its "type" keyword.
func EmbeddedTypes(src string) []string {
	f, err := parser.ParseFile(token.NewFileSet(), "", "package p\n"+src, parser.SkipObjectResolution)
	if err != nil {
		if f, err = parser.ParseFile(token.NewFileSet(), "", "package p\ntype "+src, parser.SkipObjectResolution); err != nil {
			return nil
		}
	}
	var out []string
	ast.Inspect(f, func(n ast.Node) bool {
		ts, ok := n.(*ast.TypeSpec)
		if !ok {
			return true
		}
		if st, ok := ts.Type.(*ast.StructType); ok {
			out = append(out, structEmbeds(st)...)
		}
		return false
	})
	return out
}

// structEmbeds is the types st embeds, as written: "T" or "pkg.T".
func structEmbeds(st *ast.StructType) []string {
	var out []string
	for _, field := range st.Fields.List {
		if len(field.Names) > 0 {
			continue
		}
		t := field.Type
		if star, ok := t.(*ast.StarExpr); ok {
			t = star.X
		}
		if ix, ok := t.(*ast.IndexExpr); ok {
			t = ix.X
		}
		switch x := t.(type) {
		case *ast.Ident:
			out = append(out, x.Name)
		case *ast.SelectorExpr:
			if base, ok := x.X.(*ast.Ident); ok {
				out = append(out, base.Name+"."+x.Sel.Name)
			}
		}
	}
	return out
}

// UsesMark is the hash a file's stored uses are recorded under: its content
// hash, marked when the parser rejected the file, whose uses are not known.
func UsesMark(hash string, parsed bool) string {
	if parsed {
		return hash
	}
	return "!" + hash
}
