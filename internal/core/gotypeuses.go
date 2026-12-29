package core

import (
	"bytes"
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/store"
)

// namedGoType is one package-level Go type, variable or constant whose uses are
// asked, with what a file needs to name it.
type namedGoType struct {
	name, dir, pkg string
	file           string   // the file that declares it
	value          bool     // a variable or a constant
	paths          []string // the import paths go.mod gives dir
}

// namedGoTypeOf is el as a namedGoType, false where its uses cannot be told from syntax: a
// package at the root of the project has an import path the tree does not spell.
func (e *Engine) namedGoTypeOf(el store.Element) (namedGoType, bool) {
	t := namedGoType{name: el.Name, dir: path.Dir(el.FilePath), file: el.FilePath}
	t.value = el.ElementType == "variable" || el.ElementType == "constant"
	if el.ElementType != "type" && !t.value || path.Ext(el.FilePath) != ".go" || t.dir == "." {
		return t, false
	}
	t.pkg = e.packageName(el.FilePath)
	return t, t.pkg != ""
}

// imports reports that the import path spec may be the package of t: go.mod
// gives it that path, or one of spec and the directory ends the other, which
// reaches vendored copies and GOPATH layouts.
func (t namedGoType) imports(spec string) bool {
	return slices.Contains(t.paths, spec) || strings.HasSuffix("/"+t.dir, "/"+spec) || strings.HasSuffix(spec, "/"+t.dir)
}

// spelledIn reports that src holds a string that may end an import path of t.
func (t namedGoType) spelledIn(src []byte) bool {
	return slices.ContainsFunc(append([]string{t.dir}, t.paths...), func(p string) bool {
		last := path.Base(p)
		return bytes.Contains(src, []byte(last+`"`)) || bytes.Contains(src, []byte(last+"`"))
	})
}

// goTypeSites is the sites that may name one of types and that no edge accounts
// for. With none, and every file read, the listed uses are all of them.
func (e *Engine) goTypeSites(ctx context.Context, targets []string, types []namedGoType, keep func(string) bool) (unresolvedSites, error) {
	var out unresolvedSites
	var unsure atomic.Bool
	isGo := func(f string) bool { return strings.HasSuffix(f, ".go") && keep(f) }
	records, err := e.st.Files(ctx)
	if err != nil {
		return out, err
	}
	importPaths, err := index.LoadGoImportPaths(e.projectDir, goDirsOf(records))
	if err != nil {
		return out, err
	}
	for i := range types {
		var known bool
		if types[i].paths, known = importPaths(types[i].dir); !known {
			unsure.Store(true)
		}
	}
	other, err := index.OtherImports(e.projectDir, goDirsOf(records))
	if err != nil {
		return out, err
	}
	// The scan holds the store's connection, so the build rules are read first.
	programs := index.ProgramsOf(ctx, e.st)
	var sources, declaring []string
	for _, f := range records {
		sources = append(sources, f.Path)
	}
	for _, t := range types {
		declaring = append(declaring, t.file)
	}
	programs.Seal(sources, declaring)
	var lost notRead
	found, err := e.unboundSites(ctx, targets, isGo, func(file string, src []byte) (all []int) {
		for _, t := range types {
			if !bytes.Contains(src, []byte(t.name)) || !programs.Links(file, t.file) {
				continue
			}
			lines, ok := t.lines(file, src, other)
			if !ok {
				unsure.Store(true)
			}
			all = append(all, lines...)
		}
		slices.Sort(all)
		return slices.Compact(all)
	}, &lost)
	if err != nil {
		return out, err
	}
	out = e.listSites(out, found)
	names, declared := make([]string, len(types)), make([]string, len(types))
	for i, t := range types {
		names[i], declared[i] = t.name, t.dir
	}
	// "complete" also needs the files the index leaves out.
	if out.Total == 0 {
		if out.Unsearched, err = e.unsearched(ctx, names, isGo); err != nil {
			return out, err
		}
	}
	out.Unverified = unsure.Load() || out.Unsearched != ""
	out.notChecked(lost.note())
	return out, e.eitherModule(ctx, declared, &out)
}

// lines is the lines of the Go file that may name t: bare in its own package or
// under a dot import, else through an import of its directory. Its own
// declaration and the receivers of its methods are no use of it, nor is an
// import that other gives another module. ok is false when the file could not
// be read whole and may name it.
func (t namedGoType) lines(file string, src []byte, other func(imp, from, dir string) bool) (lines []int, ok bool) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, file, src, 0)
	if f == nil || f.Name == nil {
		return nil, false
	}
	bare := path.Dir(file) == t.dir && f.Name.Name == t.pkg
	qualifiers := map[string]bool{}
	for _, spec := range f.Imports {
		p, uerr := strconv.Unquote(spec.Path.Value)
		if uerr != nil || !t.imports(p) || other != nil && other(p, path.Dir(file), t.dir) {
			continue
		}
		switch {
		case spec.Name == nil:
			qualifiers[t.pkg] = true
		case spec.Name.Name == ".":
			bare = true
		default:
			qualifiers[spec.Name.Name] = true
		}
	}
	if !bare && len(qualifiers) == 0 {
		// Of a broken file the imports may not all be read; its source still
		// spells the path of each.
		return nil, err == nil || len(f.Imports) > 0 || !t.spelledIn(src)
	}
	// named are the identifiers that declare or select something else.
	named := map[*ast.Ident]bool{}
	at := func(id *ast.Ident) {
		if line := fset.Position(id.Pos()).Line; len(lines) == 0 || lines[len(lines)-1] != line {
			lines = append(lines, line)
		}
	}
	var walk func(n ast.Node) bool
	walk = func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.ImportSpec:
			return false
		case *ast.TypeSpec:
			named[n.Name] = true
			// The type naming itself, where it is declared.
			return !(path.Dir(file) == t.dir && n.Name.Name == t.name && n.Name.Obj != nil && n.Name.Obj.Decl == n && f.Scope.Lookup(t.name) == n.Name.Obj)
		case *ast.FuncDecl:
			named[n.Name] = true
			if n.Recv != nil && path.Dir(file) == t.dir && receiverName(n.Recv) == t.name {
				ast.Inspect(n.Type, walk)
				if n.Body != nil {
					ast.Inspect(n.Body, walk)
				}
				return false
			}
		case *ast.Field:
			for _, id := range n.Names {
				named[id] = true
			}
		case *ast.ValueSpec:
			for _, id := range n.Names {
				named[id] = true
			}
		case *ast.KeyValueExpr:
			// A constant may be the key of a map or an array.
			if id, is := n.Key.(*ast.Ident); is && !t.value {
				named[id] = true
			}
		case *ast.SelectorExpr:
			named[n.Sel] = true
			if x, is := n.X.(*ast.Ident); is && x.Obj == nil && qualifiers[x.Name] && n.Sel.Name == t.name {
				at(n.Sel)
				return false
			}
		case *ast.Ident:
			if bare && n.Name == t.name && !named[n] && !t.shadowed(f, n) {
				at(n)
			}
		}
		return true
	}
	ast.Inspect(f, walk)
	return lines, err == nil
}

// shadowed reports that id names something else than t in f.
func (t namedGoType) shadowed(f *ast.File, id *ast.Ident) bool {
	if t.value {
		return id.Obj != nil && id.Obj.Kind != ast.Bad && id.Obj != f.Scope.Lookup(t.name)
	}
	return otherwiseDeclared(id)
}

// otherwiseDeclared reports that the file binds id to a variable, a constant, a
// label or a type parameter.
func otherwiseDeclared(id *ast.Ident) bool {
	if id.Obj == nil {
		return false
	}
	if id.Obj.Kind == ast.Typ {
		_, param := id.Obj.Decl.(*ast.Field)
		return param
	}
	return id.Obj.Kind != ast.Bad
}

// receiverName is the type a method receiver names, "" for none.
func receiverName(recv *ast.FieldList) string {
	if len(recv.List) == 0 {
		return ""
	}
	e := recv.List[0].Type
	for {
		switch x := e.(type) {
		case *ast.StarExpr:
			e = x.X
		case *ast.IndexExpr:
			e = x.X
		case *ast.IndexListExpr:
			e = x.X
		case *ast.ParenExpr:
			e = x.X
		case *ast.Ident:
			return x.Name
		default:
			return ""
		}
	}
}
