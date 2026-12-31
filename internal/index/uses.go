package index

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"strings"

	"github.com/FreePeak/LeanKG/internal/store"
)

// GoUse is one use of a name that needs resolving.
type GoUse = store.GoUse

// GoUses reads a Go file's uses as the indexer seeds them, so a reader can tell
// which of them made no edge.
func GoUses(src []byte) ([]GoUse, error) {
	var seeds [][]goSeed
	var imports map[string]string
	var bare bareImports
	var err error
	// The walk of a rejected file's partial tree must not take the server down.
	if perr := recoverExtract(func() { _, seeds, imports, bare, _, _, err = goDefinitions(src, nil) }); perr != nil {
		return nil, perr
	}
	if err != nil {
		return nil, err
	}
	return goUses(seeds, imports, bare), nil
}

func goUses(seeds [][]goSeed, imports map[string]string, bare bareImports) []GoUse {
	var out []GoUse
	for _, list := range append(seeds[:len(seeds):len(seeds)], bare.uses, bare.dynamic) {
		for _, s := range list {
			u := GoUse{Name: s.Name, Import: imports[s.Alias], Method: s.Kind == "method", Call: s.Call, Line: s.Line, Dynamic: s.Kind == dynamicSeed}
			switch r := s.Recv; {
			case r.Qual != "":
				u.RecvImport = r.Qual
			case r.Ctor == "" && r.Field == "" && r.Method == "" && r.Elem == "":
				u.RecvImport, u.RecvType = r.Type.Path, r.Type.Name
			}
			out = append(out, u)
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

// dynamicSeed marks a call with no name to resolve; no edge is built from it.
const dynamicSeed = "dynamic"

// RepoImports reports, for the repository at root holding Go files in dirs,
// whether an import path names one of its own packages.
func RepoImports(root string, dirs map[string]bool) (func(imp string) bool, error) {
	mods, err := loadGoModules(root, dirs, nil, nil)
	if err != nil {
		return nil, err
	}
	return func(imp string) bool {
		first, _, _ := strings.Cut(imp, "/")
		for _, m := range mods {
			if imp == m.path || strings.HasPrefix(imp, m.path+"/") {
				return true
			}
			if m.path == "std" && !strings.Contains(first, ".") && dirs[path.Join(m.dir, imp)] {
				return true
			}
		}
		if mods == nil {
			for d := range dirs {
				if strings.HasSuffix(imp, "/"+d) {
					return true
				}
			}
		}
		return false
	}, nil
}
