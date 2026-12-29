package core

// Who uses a Go struct field. Fields are not stored, so the answer is made when
// asked: the declaration is read here from the syntax, and the places that use
// it are typed apart from this process (fieldtypes.go).

import (
	"cmp"
	"context"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/store"
)

// declaredField is a field declaration an answer is about.
type declaredField struct {
	FieldDecl
	source string
}

// fieldLookup finds, by syntax, the field of one name that a type declares or
// has promoted from what it embeds, the shallowest first.
type fieldLookup struct {
	e       *Engine
	ctx     context.Context
	name    string
	resolve func(imp, from string) []string
	seen    map[string]bool
	has     []string // the fields the asked struct declares itself
	open    bool     // a type that was not read may declare it
}

func (f *fieldLookup) find(asked store.Element) (found []declaredField, err error) {
	level := []store.Element{asked}
	for depth := 0; len(level) > 0 && len(found) == 0 && depth < 10; depth++ {
		var next []store.Element
		for i := 0; i < len(level); i++ {
			el := level[i]
			if f.seen[el.QualifiedName] {
				continue
			}
			f.seen[el.QualifiedName] = true
			src, err := f.e.readFile(el.FilePath)
			if err != nil {
				f.open = true
				continue
			}
			fset := token.NewFileSet()
			a, _ := parser.ParseFile(fset, el.FilePath, src, parser.SkipObjectResolution)
			spec := typeSpecOf(fset, a, el)
			if spec == nil {
				f.open = true
				continue
			}
			st, ok := spec.Type.(*ast.StructType)
			if !ok {
				// An alias, or a type defined from another: the fields are that one's.
				if level, err = f.elements(level, a, el, spec.Type); err != nil {
					return nil, err
				}
				continue
			}
			ids := fieldIdents(st)
			var names []string
			for _, id := range ids {
				names = append(names, id.Name)
			}
			if depth == 0 {
				f.has = append(f.has, names...)
			}
			for i, id := range ids {
				if id.Name == f.name {
					at := fset.PositionFor(id.Pos(), false)
					found = append(found, declaredField{FieldDecl{File: el.FilePath, Owner: el.Name, Line: at.Line, Offset: at.Offset, Fields: names, Index: i},
						cutSource(strings.Split(string(src), "\n")[at.Line-1])})
				}
			}
			for _, field := range st.Fields.List {
				if len(field.Names) == 0 {
					if next, err = f.elements(next, a, el, field.Type); err != nil {
						return nil, err
					}
				}
			}
		}
		level = next
	}
	return found, nil
}

// typeSpecOf is the declaration of the type el in a, nil when it is not there.
func typeSpecOf(fset *token.FileSet, a *ast.File, el store.Element) (spec *ast.TypeSpec) {
	if a == nil {
		return nil
	}
	ast.Inspect(a, func(n ast.Node) bool {
		if t, ok := n.(*ast.TypeSpec); ok && spec == nil && t.Name.Name == el.Name {
			if line := fset.PositionFor(t.Pos(), false).Line; line >= el.LineStart && line <= el.LineEnd {
				spec = t
			}
		}
		return spec == nil
	})
	return spec
}

// elements adds to list the project types that the type expression t, written in
// the file a of el, names.
func (f *fieldLookup) elements(list []store.Element, a *ast.File, el store.Element, t ast.Expr) ([]store.Element, error) {
	id := embeddedIdent(t)
	if id == nil {
		return list, nil
	}
	qualifier := ""
	if sel, ok := bareEmbed(t).(*ast.SelectorExpr); ok {
		if x, ok := sel.X.(*ast.Ident); ok {
			qualifier = x.Name
		}
	}
	var dirs []string
	if qualifier == "" {
		dirs = append(dirs, path.Dir(el.FilePath))
	}
	for _, spec := range a.Imports {
		p, _ := strconv.Unquote(spec.Path.Value)
		name := index.DefaultPackageName(p)
		if spec.Name != nil {
			name = spec.Name.Name
		}
		if name == qualifier || qualifier == "" && name == "." {
			dirs = append(dirs, f.resolve(p, path.Dir(el.FilePath))...)
		}
	}
	named, err := f.e.st.FindNamed(f.ctx, id.Name)
	if err != nil {
		return nil, err
	}
	before := len(list)
	for _, n := range named {
		if n.Name == id.Name && n.ElementType == "type" && slices.Contains(dirs, path.Dir(n.FilePath)) {
			list = append(list, n)
		}
	}
	f.open = f.open || len(list) == before
	return list, nil
}

// goFieldWalk answers callers for "Type.field", "pkg.Type.field" or
// "file::Type.field". It returns no walk and no error when symbol is not one,
// and an UnknownSymbolError that says what the type lacks. No type is checked
// for a name that no declaration has as a field.
func (e *Engine) goFieldWalk(ctx context.Context, out Relations, symbol string, keep func(string) bool, dirty []string) ([]*seedWalk, error) {
	file, name, qualified := strings.Cut(strings.TrimSpace(symbol), "::")
	if !qualified {
		file, name = "", file
	}
	parts := strings.Split(name, ".")
	if e.projectDir == "" || len(parts) < 2 || len(parts) > 3 || slices.ContainsFunc(parts, func(p string) bool { return !identifier.MatchString(p) }) {
		return nil, nil
	}
	pkg, typ, field := "", parts[len(parts)-2], parts[len(parts)-1]
	if len(parts) == 3 {
		pkg = parts[0]
	}
	named, err := e.st.FindNamed(ctx, typ)
	if err != nil {
		return nil, err
	}
	named = slices.DeleteFunc(named, func(el store.Element) bool {
		return el.Name != typ || el.ElementType != "type" || path.Ext(el.FilePath) != ".go" ||
			file != "" && el.FilePath != file && !strings.HasSuffix(el.FilePath, "/"+file) ||
			pkg != "" && path.Base(path.Dir(el.FilePath)) != pkg && e.packageName(el.FilePath) != pkg
	})
	if len(named) == 0 {
		return nil, nil
	}
	records, err := e.st.Files(ctx)
	if err != nil {
		return nil, err
	}
	// The working folder is read, so its new files count as well.
	for _, f := range dirty {
		if !slices.ContainsFunc(records, func(r store.FileRecord) bool { return r.Path == f }) {
			records = append(records, store.FileRecord{Path: f})
		}
	}
	resolve, err := index.ImportDirsFrom(e.projectDir, goDirsOf(records))
	if err != nil {
		return nil, err
	}
	var fields []declaredField
	var lacking store.Element
	var has []string
	for _, el := range named {
		l := &fieldLookup{e: e, ctx: ctx, name: field, resolve: resolve, seen: map[string]bool{}}
		found, err := l.find(el)
		if err != nil {
			return nil, err
		}
		for _, d := range found {
			if !slices.ContainsFunc(fields, func(g declaredField) bool { return g.File == d.File && g.Offset == d.Offset }) {
				fields = append(fields, d)
			}
		}
		if len(found) == 0 && !l.open && len(l.has) > 0 {
			lacking, has = el, l.has
		}
	}
	if len(fields) == 0 {
		if has == nil {
			return nil, nil
		}
		// A method of the name is a member, asked for with no edge known.
		methods, err := e.st.FindNamed(ctx, field)
		if err != nil || slices.ContainsFunc(methods, func(m store.Element) bool { return m.Name == field && m.ElementType == "method" }) {
			return nil, err
		}
		slices.SortStableFunc(has, func(a, b string) int {
			return cmp.Compare(editDistance(strings.ToLower(a), strings.ToLower(field)), editDistance(strings.ToLower(b), strings.ToLower(field)))
		})
		return nil, &UnknownSymbolError{Symbol: symbol, said: fmt.Sprintf("%s is declared at %s:%d and has no field or method %s; nearest fields: %s",
			typ, lacking.FilePath, lacking.LineStart, field, strings.Join(has[:min(len(has), 5)], ", "))}
	}
	if len(fields) > answeredCandidates {
		for _, f := range fields {
			out.Candidates = append(out.Candidates, f.File+"::"+f.Owner+"."+field)
		}
		return []*seedWalk{{out: out, done: true}}, nil
	}

	req := FieldRequest{Root: e.projectDir, Name: field, Type: typ}
	for _, r := range records {
		if strings.HasSuffix(r.Path, ".go") && filepath.IsLocal(filepath.FromSlash(r.Path)) {
			req.Files = append(req.Files, r.Path)
		}
	}
	for _, f := range fields {
		req.Decls = append(req.Decls, f.FieldDecl)
	}
	var reply FieldReply
	failed := "no type checker runs in this process"
	if e.fields != nil {
		failed = ""
		if reply, err = e.fields(ctx, req); err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			failed = OneLine(err.Error())
		} else if len(reply.Fields) != len(fields) {
			failed = "the type checker answered for other fields"
		}
	}
	links, err := index.LinkedGo(e.projectDir)
	if err != nil {
		return nil, err
	}
	programs := index.ProgramsOf(ctx, e.st)
	var walks []*seedWalk
	for i, f := range fields {
		w := &seedWalk{out: out}
		w.out.Seed, w.out.Depth = f.File+"::"+f.Owner+"."+field, 0
		w.out.Declared = fmt.Sprintf("%s:%d field %s.%s (uses by reflection, whole-value copy or comparison are not covered) | %s", f.File, f.Line, f.Owner, field, f.source)
		if failed != "" {
			w.missed = unresolvedSites{Unverified: true, Unsearched: "uses not typed, search for them: " + failed}
			walks = append(walks, w)
			continue
		}
		places := reply.Fields[i]
		w.rows = places.Rows
		sources := map[string][]byte{}
		for at := range places.Possible {
			from, _ := splitSite(at)
			src, read := sources[from]
			if !read {
				src, err = e.readFile(from)
				places.Unverified = places.Unverified || err != nil
				sources[from] = src
			}
			if !keep(from) || src != nil && !programs.LinksSource(from, src, f.File) {
				delete(places.Possible, at)
			}
		}
		w.missed = e.listSites(unresolvedSites{Unverified: places.Unverified}, places.Possible)
		if w.missed.Total == 0 {
			if w.missed.Unsearched, err = e.fieldUnsearched(ctx, field, f.File, places, resolve, keep); err != nil {
				return nil, err
			}
			w.missed.Unverified = w.missed.Unverified || w.missed.Unsearched != ""
		}
		w.missed.Unsearched = strings.TrimPrefix(w.missed.Unsearched+"\n"+places.Unread, "\n")
		w.missed.Unsearched = strings.TrimSuffix(w.missed.Unsearched, "\n")
		left := slices.DeleteFunc(slices.Clone(links), func(l string) bool {
			return !keep(l) || slices.Contains(req.Files, l) || !token.IsExported(field) && path.Dir(l) != path.Dir(f.File)
		})
		if len(left) > 0 {
			w.missed.Unverified = true
			w.missed.Unsearched = joinLines([]string{w.missed.Unsearched, someFiles("not searched, links: ", left)})
		}
		walks = append(walks, w)
	}
	return walks, nil
}

// fieldUnsearched names the files outside the index that may use the field: what
// "complete" also needs, as for a type.
func (e *Engine) fieldUnsearched(ctx context.Context, field, declFile string, places FieldPlaces,
	resolve func(imp, from string) []string, keep func(string) bool) (string, error) {
	types := map[string]bool{}
	for _, n := range places.Names {
		types[n] = true
	}
	names := append(slices.Sorted(maps.Keys(types)), field)
	tree, err := e.vendorTree(ctx, keep)
	if err != nil {
		return "", err
	}
	if len(tree.files) > 0 && token.IsExported(field) {
		var mu sync.Mutex
		var hit []string
		err = e.read(ctx, tree, []string{declFile}, names, func(file string, src []byte, specs []string, _ bool) {
			if src != nil && spellsField(src, field, types, nil, nil) && slices.ContainsFunc(specs, func(s string) bool {
				return slices.ContainsFunc(resolve(s, path.Dir(file)), func(dir string) bool { return slices.Contains(places.Seen, dir) })
			}) {
				mu.Lock()
				defer mu.Unlock()
				hit = append(hit, file)
			}
		})
		if err != nil || len(hit) > 0 {
			slices.Sort(hit)
			return someFiles("not searched, vendored code that may use it: ", hit), err
		}
	}
	return e.unsearched(ctx, names, func(g string) bool { return strings.HasSuffix(g, ".go") && keep(g) })
}
