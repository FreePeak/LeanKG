package core

// Who uses a Go struct field. Fields are not stored, so the answer is read from
// the sources at query time and typed by go/types: the project's packages from
// their files, every other import left unknown. A place whose value is not
// typed is possible; only a typed one is certain or dropped.

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/store"
)

var fieldMu sync.Mutex

// goLoader parses and type-checks the packages of the project, once each.
type goLoader struct {
	root, name, typ string // the field asked for, and the type it was asked of
	fset            *token.FileSet
	dirs            map[string][]string // package directory -> its Go files
	resolve         func(string) (string, bool)
	build           build.Context
	declFile        string
	names           map[string]bool // the type and the types made of it: aliases, containers
	home            namedGoType
	files           map[string]*goSource
	pkgs            map[string]*types.Package // nil while being checked
	held            map[string]bool           // packages whose files are still to be scanned
}

type goSource struct {
	ast    *ast.File // nil when nothing of it could be read
	src    []byte
	built  bool // taken by the build the types are read for
	broken bool
}

// load parses the files of dir. A function body that does not spell the field
// cannot hold a use of it, and is dropped.
func (l *goLoader) load(dir string) []*goSource {
	var wg sync.WaitGroup
	gate := make(chan struct{}, runtime.GOMAXPROCS(0))
	out := make([]*goSource, len(l.dirs[dir]))
	var fresh []int
	for i, file := range l.dirs[dir] {
		if out[i] = l.files[file]; out[i] == nil || out[i].ast == nil && !out[i].broken {
			fresh = append(fresh, i)
		}
	}
	for _, i := range fresh {
		file := l.dirs[dir][i]
		wg.Add(1)
		gate <- struct{}{}
		go func() {
			defer func() { <-gate; wg.Done() }()
			s := &goSource{}
			var err error
			if s.src, err = os.ReadFile(filepath.Join(l.root, filepath.FromSlash(file))); err == nil {
				// The build rule is read from the source at hand, not from the file again.
				ctxt := l.build
				ctxt.OpenFile = func(string) (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(s.src)), nil }
				match, merr := ctxt.MatchFile(filepath.Join(l.root, filepath.FromSlash(dir)), path.Base(file))
				s.built = file == l.declFile || match && merr == nil
				s.ast, err = parser.ParseFile(l.fset, file, s.src, parser.SkipObjectResolution)
			}
			if s.broken = err != nil; s.ast != nil {
				l.trim(s)
			}
			out[i] = s
		}()
	}
	wg.Wait()
	for _, i := range fresh {
		l.files[l.dirs[dir][i]] = out[i]
	}
	return out
}

// trim drops what cannot hold a use: the body of a function, and the elements
// of a literal of a written type, where they do not spell the field or its type.
// A table of thousands of values is otherwise much of the memory.
func (l *goLoader) trim(s *goSource) {
	tf := l.fset.File(s.ast.FileStart)
	quiet := func(n ast.Node) bool { return !l.spells(s.src[tf.Offset(n.Pos()):tf.Offset(n.End())]) }
	ast.Inspect(s.ast, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncDecl:
			if n.Body != nil && quiet(n.Body) && quiet(n) {
				n.Body = nil
			}
		case *ast.CompositeLit:
			// The length of an array counted from its elements stays unread.
			if len(n.Elts) > 8 && n.Type != nil && quiet(n) {
				n.Elts = nil
			}
		}
		return true
	})
}

// spells reports that src may use the field: by its name, or where a literal of
// the type, which gives the values without names, may be written.
func (l *goLoader) spells(src []byte) bool {
	if bytes.Contains(src, []byte(l.name)) {
		return true
	}
	for name := range l.names {
		if opens(src, name) {
			return true
		}
	}
	return false
}

// opens reports that src writes name where a literal or a conversion of it, or
// of a generic or container form of it, begins.
func opens(src []byte, name string) bool {
	for i := 0; ; {
		j := bytes.Index(src[i:], []byte(name))
		if j < 0 {
			return false
		}
		start, end := i+j, i+j+len(name)
		i = end
		if r, _ := utf8.DecodeLastRune(src[:start]); r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) {
			continue
		}
		rest := bytes.TrimLeft(src[end:min(end+8, len(src))], " \t")
		if len(rest) > 0 && (strings.IndexByte("{[](", rest[0]) >= 0 || bytes.HasPrefix(rest, []byte(")("))) {
			return true
		}
	}
}

// madeOf matches a type declaration, up to the type it is made of: "A = T",
// "B T", "L []T", "M map[T]*p.U".
var madeOf = regexp.MustCompile(`^(\w+)(?:\[\w ,~|.*]+ [\w ,~|.*]+\])?\s*=?\s*([\*\[\]\w\.]+)`)

// typeDecls is each type a file declares and what it is made of.
func typeDecls(src []byte) (out [][2]string) {
	add := func(line []byte) {
		if m := madeOf.FindSubmatch(bytes.TrimSpace(line)); m != nil {
			out = append(out, [2]string{string(m[1]), string(m[2])})
		}
	}
	for i := 0; ; {
		j := bytes.Index(src[i:], []byte("\ntype "))
		if j < 0 {
			return out
		}
		i += j + len("\ntype ")
		rest := src[i:]
		if group, ok := bytes.CutPrefix(rest, []byte("(")); ok {
			group, _, _ = bytes.Cut(group, []byte("\n)"))
			for line := range bytes.SplitSeq(group, []byte("\n")) {
				add(line)
			}
			continue
		}
		line, _, _ := bytes.Cut(rest, []byte("\n"))
		add(line)
	}
}

// typeNames is start and every type of decls made of one of them.
func typeNames(decls [][2]string, start ...string) map[string]bool {
	names := map[string]bool{}
	for _, n := range start {
		names[n] = true
	}
	for grown := true; grown; {
		grown = false
		for _, d := range decls {
			if !names[d[0]] && slices.ContainsFunc(strings.FieldsFunc(d[1], func(r rune) bool { return strings.ContainsRune("*[].", r) }),
				func(w string) bool { return names[w] }) {
				names[d[0]], grown = true, true
			}
		}
	}
	return names
}

// shape is the fields of a struct as written: a struct of the same shape can be
// converted to it, and back.
func shape(st *ast.StructType) string {
	var b strings.Builder
	for _, f := range st.Fields.List {
		for _, n := range f.Names {
			b.WriteString(n.Name + " ")
		}
		b.WriteString(types.ExprString(f.Type) + ";")
	}
	return b.String()
}

// Import is the package of an import path as another package sees it.
func (l *goLoader) Import(spec string) (*types.Package, error) {
	dir, ok := l.resolve(spec)
	if !ok {
		return nil, fmt.Errorf("%s is not of the project", spec)
	}
	return l.pkg(dir)
}

func (l *goLoader) pkg(dir string) (*types.Package, error) {
	if p, seen := l.pkgs[dir]; seen {
		if p == nil {
			return nil, fmt.Errorf("import cycle at %s", dir)
		}
		return p, nil
	}
	l.pkgs[dir] = nil
	var files []*ast.File
	name := ""
	for _, s := range l.load(dir) {
		if s.built && s.ast != nil && !strings.HasSuffix(l.fset.PositionFor(s.ast.Package, false).Filename, "_test.go") {
			if name = cmp.Or(name, s.ast.Name.Name); s.ast.Name.Name == name {
				files = append(files, s.ast)
			}
		}
	}
	l.pkgs[dir] = l.check(dir, files, nil)
	// Only the scan lets syntax go: the lookup still reads the declarations.
	if l.held != nil && !l.held[dir] {
		l.release(dir)
	}
	return l.pkgs[dir], nil
}

// release drops the syntax of the files of dir, which the package read from
// them no longer needs: it is most of the memory of a question. The source of a
// file that may use the field stays.
func (l *goLoader) release(dir string) {
	for _, file := range l.dirs[dir] {
		switch s := l.files[file]; {
		case s == nil || file == l.declFile || s.ast == nil:
		case l.spells(s.src):
			// The build rule, all that is read of it later, stands above the clause.
			s.src = bytes.Clone(s.src[:l.fset.File(s.ast.FileStart).Offset(s.ast.Package)])
			s.ast = nil
		default:
			delete(l.files, file)
		}
	}
}

// check types files as one package; errors leave the value they concern unknown.
func (l *goLoader) check(dir string, files []*ast.File, info *types.Info) *types.Package {
	conf := types.Config{Importer: l, IgnoreFuncBodies: info == nil, FakeImportC: true,
		Sizes: types.SizesFor("gc", l.build.GOARCH), Error: func(error) {}}
	p, _ := conf.Check(dir, l.fset, files, info)
	return p
}

// units are the packages of dir as they are compiled for tests: each package
// clause with its files. A file the build leaves out is a unit of its own, with
// no types.
func (l *goLoader) units(dir string) (typed map[string][]*goSource, left []*goSource) {
	typed = map[string][]*goSource{}
	for _, s := range l.load(dir) {
		if s.built && s.ast != nil {
			typed[s.ast.Name.Name] = append(typed[s.ast.Name.Name], s)
		} else {
			left = append(left, s)
		}
	}
	return typed, left
}

func (l *goLoader) typeUnit(dir string, unit []*goSource) *types.Info {
	info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Uses: map[*ast.Ident]types.Object{},
		Defs: map[*ast.Ident]types.Object{}, Selections: map[*ast.SelectorExpr]*types.Selection{}}
	files := make([]*ast.File, len(unit))
	for i, s := range unit {
		files[i] = s.ast
	}
	l.check(dir, files, info)
	return info
}

// fieldOf is a field as a type has it.
type fieldOf struct {
	decl, owner string // "file:line" of the field, and the type that declares it
	shape       string // of the struct that declares it
	file        string
	at          token.Position
}

func (l *goLoader) is(v types.Object, f fieldOf) bool {
	field, ok := v.(*types.Var)
	if !ok || !field.IsField() {
		return false
	}
	at := l.fset.PositionFor(field.Origin().Pos(), false)
	return at.Filename == f.at.Filename && at.Offset == f.at.Offset
}

// lookup finds the field asked of the type el declares. missing names the
// fields it has when it has no member of the name.
func (l *goLoader) lookup(el store.Element) (f fieldOf, missing []string, ok bool) {
	l.declFile = el.FilePath
	typed, _ := l.units(path.Dir(el.FilePath))
	for _, unit := range typed {
		if !slices.ContainsFunc(unit, func(s *goSource) bool { return l.fset.PositionFor(s.ast.Package, false).Filename == el.FilePath }) {
			continue
		}
		info := l.typeUnit(path.Dir(el.FilePath), unit)
		for id, obj := range info.Defs {
			tn, is := obj.(*types.TypeName)
			if at := l.fset.PositionFor(id.Pos(), false); !is || id.Name != el.Name || at.Filename != el.FilePath || at.Line < el.LineStart || at.Line > el.LineEnd {
				continue
			}
			st, is := tn.Type().Underlying().(*types.Struct)
			if !is {
				return f, nil, false
			}
			found, _, _ := types.LookupFieldOrMethod(tn.Type(), true, tn.Pkg(), l.name)
			if v, is := found.(*types.Var); is && v.IsField() {
				f.at = l.fset.PositionFor(v.Origin().Pos(), false)
				f.file, f.owner = f.at.Filename, el.Name
				f.decl = f.file + ":" + strconv.Itoa(f.at.Line)
				for _, s := range l.files[f.file].ast.Decls {
					if g, is := s.(*ast.GenDecl); is && g.Pos() <= v.Origin().Pos() && v.Origin().Pos() < g.End() {
						for _, spec := range g.Specs {
							if t, is := spec.(*ast.TypeSpec); is && t.Pos() <= v.Origin().Pos() && v.Origin().Pos() < t.End() {
								f.owner = t.Name.Name
								if st, is := t.Type.(*ast.StructType); is {
									f.shape = shape(st)
								}
							}
						}
					}
				}
				return f, nil, true
			}
			// An embedded type that is not read may hold the member.
			if found != nil || opaque(st, map[*types.Struct]bool{}) {
				return f, nil, false
			}
			for i := range st.NumFields() {
				missing = append(missing, st.Field(i).Name())
			}
			slices.SortStableFunc(missing, func(a, b string) int {
				return cmp.Compare(editDistance(strings.ToLower(a), strings.ToLower(l.name)), editDistance(strings.ToLower(b), strings.ToLower(l.name)))
			})
			return f, missing, false
		}
	}
	return f, nil, false
}

// opaque reports that st embeds, at some depth, a type that is not known.
func opaque(st *types.Struct, seen map[*types.Struct]bool) bool {
	seen[st] = true
	for i := range st.NumFields() {
		if v := st.Field(i); v.Embedded() {
			t := v.Type()
			if p, ok := t.(*types.Pointer); ok {
				t = p.Elem()
			}
			if t == types.Typ[types.Invalid] {
				return true
			}
			if in, ok := t.Underlying().(*types.Struct); ok && !seen[in] && opaque(in, seen) {
				return true
			}
		}
	}
	return false
}

// exposes reports that the exported declarations of p can hand a value with the
// field to a package that does not import its package. An unknown type may.
func (l *goLoader) exposes(p *types.Package, f fieldOf) bool {
	seen := map[types.Type]bool{}
	var has func(types.Type) bool
	has = func(t types.Type) bool {
		if seen[t] {
			return false
		}
		seen[t] = true
		switch t := t.(type) {
		case *types.Basic:
			return t.Kind() == types.Invalid
		case *types.Alias:
			return has(types.Unalias(t))
		case *types.Named:
			for i := range t.NumMethods() {
				if m := t.Method(i); m.Exported() && has(m.Type()) {
					return true
				}
			}
			for i := range t.TypeArgs().Len() {
				if has(t.TypeArgs().At(i)) {
					return true
				}
			}
			return has(t.Underlying())
		case *types.Map:
			return has(t.Key()) || has(t.Elem())
		case interface{ Elem() types.Type }:
			return has(t.Elem())
		case *types.Struct:
			for i := range t.NumFields() {
				if v := t.Field(i); l.is(v, f) || (v.Exported() || v.Embedded()) && has(v.Type()) {
					return true
				}
			}
		case *types.Signature:
			return has(t.Params()) || has(t.Results())
		case *types.Tuple:
			for i := range t.Len() {
				if has(t.At(i).Type()) {
					return true
				}
			}
		case *types.Interface:
			for i := range t.NumMethods() {
				if has(t.Method(i).Type()) {
					return true
				}
			}
		}
		return false
	}
	return slices.ContainsFunc(p.Scope().Names(), func(n string) bool {
		o := p.Scope().Lookup(n)
		return o.Exported() && has(o.Type())
	})
}

// fieldSites is what the sources say of one field.
type fieldSites struct {
	rows       map[[3]string]*Relation // file, enclosing declaration, reads or writes
	possible   map[string]string       // "file:line" -> source
	lines      map[string]bool         // the certain "file:line"
	unverified bool
}

// scan reads the uses in one file; info is nil where the file is not typed.
func (l *goLoader) scan(s *goSource, info *types.Info, f fieldOf, out *fieldSites) {
	if s.ast == nil || !l.spells(s.src) {
		out.unverified = out.unverified || s.broken && l.spells(s.src)
		return
	}
	out.unverified = out.unverified || s.broken
	if info == nil {
		info = &types.Info{}
	}
	file := l.fset.PositionFor(s.ast.Package, false).Filename
	lines := strings.Split(string(s.src), "\n")
	writes := map[ast.Expr]bool{}
	decl := ""
	add := func(n ast.Node, certain, write bool) {
		line := l.fset.PositionFor(n.Pos(), false).Line
		if line < 1 || line > len(lines) {
			return
		}
		at := file + ":" + strconv.Itoa(line)
		if !certain {
			out.possible[at] = strings.Clone(cutSource(lines[line-1]))
			return
		}
		rel := "reads"
		if write {
			rel = "writes"
		}
		key := [3]string{file, decl, rel}
		if out.rows[key] == nil {
			out.rows[key] = &Relation{File: file, Symbol: file + "::" + decl, Rel: rel, Depth: 1}
		}
		if r := out.rows[key]; !slices.Contains(r.Lines, line) {
			r.Lines, r.Source = append(r.Lines, line), append(r.Source, strings.Clone(cutSource(lines[line-1])))
		}
		out.lines[at] = true
	}
	structOf := func(lit *ast.CompositeLit) (*types.Struct, bool) {
		t := info.Types[lit].Type
		if t == nil {
			return nil, false
		}
		if p, ok := t.Underlying().(*types.Pointer); ok {
			t = p.Elem()
		}
		st, ok := t.Underlying().(*types.Struct)
		return st, ok || t.Underlying() != types.Typ[types.Invalid]
	}
	external := func(t ast.Expr) bool {
		sel, ok := t.(*ast.SelectorExpr)
		if !ok {
			return false
		}
		x, ok := sel.X.(*ast.Ident)
		if !ok {
			return false
		}
		p, ok := info.Uses[x].(*types.PkgName)
		if !ok {
			return false
		}
		_, ours := l.resolve(p.Imported().Path())
		return !ours && !l.home.imports(p.Imported().Path())
	}
	visit := func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.AssignStmt:
			for _, x := range n.Lhs {
				writes[ast.Unparen(x)] = true
			}
		case *ast.IncDecStmt:
			writes[ast.Unparen(n.X)] = true
		case *ast.RangeStmt:
			writes[n.Key], writes[n.Value] = true, true
		case *ast.UnaryExpr:
			if n.Op == token.AND {
				writes[ast.Unparen(n.X)] = true
			}
		case *ast.SelectorExpr:
			if n.Sel.Name != l.name {
				break
			}
			if sel := info.Selections[n]; sel != nil {
				if l.is(sel.Obj(), f) {
					// A field promoted past a type that is not read may be hidden by it.
					st, ok := deref(sel.Recv()).Underlying().(*types.Struct)
					add(n.Sel, len(sel.Index()) == 1 || ok && !opaque(st, map[*types.Struct]bool{}), writes[n])
				}
			} else if x, ok := n.X.(*ast.Ident); info.Uses[n.Sel] == nil && (!ok || !isPkgName(info.Uses[x])) {
				add(n.Sel, false, false)
			}
		case *ast.TypeSpec:
			// A conversion copies the field and need not spell it or its type.
			st, ok := n.Type.(*ast.StructType)
			if ok && shape(st) == f.shape && (token.IsExported(l.name) || path.Dir(file) == path.Dir(f.file)) &&
				(file != f.file || f.at.Offset < l.fset.PositionFor(st.Pos(), false).Offset || f.at.Offset > l.fset.PositionFor(st.End(), false).Offset) {
				add(n.Name, false, false)
			}
		case *ast.CompositeLit:
			st, known := structOf(n)
			for i, elt := range n.Elts {
				kv, keyed := elt.(*ast.KeyValueExpr)
				if !keyed {
					switch {
					case st != nil && i < st.NumFields() && l.is(st.Field(i), f):
						add(elt, true, true)
					// Of a literal whose type is not read, the field is a guess.
					case !known && (n.Type == nil || l.names[typeName(n.Type)]):
						add(elt, false, false)
					}
					continue
				}
				key, ok := kv.Key.(*ast.Ident)
				if !ok || key.Name != l.name {
					continue
				}
				switch obj := info.Uses[key]; {
				case l.is(obj, f):
					add(key, true, true)
				case obj != nil || external(n.Type):
				case !known || st != nil:
					add(key, false, false)
				}
			}
		}
		return true
	}
	for _, d := range s.ast.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			decl = d.Name.Name
			if d.Recv != nil {
				decl = receiverName(d.Recv) + "." + decl
			}
			ast.Inspect(d, visit)
		case *ast.GenDecl:
			for _, spec := range d.Specs {
				switch spec := spec.(type) {
				case *ast.TypeSpec:
					decl = spec.Name.Name
				case *ast.ValueSpec:
					decl = spec.Names[0].Name
				}
				ast.Inspect(spec, visit)
			}
		}
	}
}

// typeName is the name a type is written with, "" for one that has none.
func typeName(t ast.Expr) string {
	switch t := t.(type) {
	case *ast.Ident:
		return t.Name
	case *ast.SelectorExpr:
		return t.Sel.Name
	case *ast.IndexExpr:
		return typeName(t.X)
	case *ast.IndexListExpr:
		return typeName(t.X)
	}
	return ""
}

func deref(t types.Type) types.Type {
	if p, ok := t.Underlying().(*types.Pointer); ok {
		return p.Elem()
	}
	return t
}

func isPkgName(o types.Object) bool { _, ok := o.(*types.PkgName); return ok }

// uses reads every package that can have a value of the field: the declaring
// one, and for an exported field those that import it or a package that hands
// its type on. seen is those packages.
func (l *goLoader) uses(ctx context.Context, f fieldOf, t namedGoType) (out *fieldSites, seen map[string]bool, err error) {
	out = &fieldSites{rows: map[[3]string]*Relation{}, possible: map[string]string{}, lines: map[string]bool{}}
	home := path.Dir(f.file)
	exported := token.IsExported(l.name)
	importers := map[string][]string{}
	unread := map[string]bool{} // imports with a path that no directory was found for
	var decls [][2]string
	var mu sync.Mutex
	l.home = t
	for dir, files := range l.dirs {
		if !exported && dir != home {
			continue
		}
		sideBySide(ctx, len(files), func(i int) {
			src, rerr := os.ReadFile(filepath.Join(l.root, filepath.FromSlash(files[i])))
			if rerr != nil {
				return
			}
			made := typeDecls(src)
			var specs []*ast.ImportSpec
			// Of a file that does not parse, the imports read so far count.
			if a, _ := parser.ParseFile(token.NewFileSet(), files[i], src, parser.ImportsOnly); a != nil && exported {
				specs = a.Imports
			}
			mu.Lock()
			defer mu.Unlock()
			decls = append(decls, made...)
			for _, s := range specs {
				spec, uerr := strconv.Unquote(s.Path.Value)
				to, ok := l.resolve(spec)
				if !ok && uerr == nil && strings.Contains(spec, "/") {
					if t.imports(spec) {
						to, ok = t.dir, true
					} else {
						unread[spec] = true
					}
				}
				if ok {
					importers[to] = append(importers[to], dir)
				}
			}
		})
	}
	l.names = typeNames(decls, l.typ, f.owner)
	// What may still be scanned keeps its syntax; every other package lets it go.
	l.held = map[string]bool{home: true}
	for todo := []string{home}; len(todo) > 0; todo = todo[1:] {
		for _, dir := range importers[todo[0]] {
			if !l.held[dir] {
				l.held[dir], todo = true, append(todo, dir)
			}
		}
	}
	seen = map[string]bool{}
	queue, read := []string{home}, map[string]bool{}
	for len(queue) > 0 && ctx.Err() == nil {
		from := queue[0]
		queue = queue[1:]
		for _, dir := range append([]string{from}, importers[from]...) {
			// The home package is read first; another may be both an importer
			// of it and one that hands it on.
			if read[dir] || dir == home && from != home {
				continue
			}
			read[dir], seen[dir] = true, true
			typed, left := l.units(dir)
			for _, unit := range typed {
				if !slices.ContainsFunc(unit, func(s *goSource) bool { return l.spells(s.src) }) {
					continue
				}
				info := l.typeUnit(dir, unit)
				for _, s := range unit {
					// An unexported name means the field in its own package only.
					if exported || dir == home && s.ast.Name.Name == t.pkg {
						l.scan(s, info, f, out)
					}
				}
			}
			for _, s := range left {
				if exported || dir == home {
					l.scan(s, nil, f, out)
				}
			}
			if exported && dir != home && len(importers[dir]) > 0 {
				if p, perr := l.pkg(dir); perr == nil && l.exposes(p, f) {
					queue = append(queue, dir)
				}
			}
			delete(l.held, dir)
			l.release(dir)
		}
	}
	// A project package imported by a path that was not read has no importers.
	for spec := range unread {
		for dir := range seen {
			out.unverified = out.unverified || strings.HasSuffix("/"+dir, "/"+spec) || strings.HasSuffix(spec, "/"+dir)
		}
	}
	return out, seen, ctx.Err()
}

// goFieldWalk answers callers for "Type.field", "pkg.Type.field" or
// "file::Type.field". It returns no walk and no error when symbol is not one,
// and an UnknownSymbolError that says what the type lacks.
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
	l := &goLoader{root: e.projectDir, name: field, typ: typ, names: map[string]bool{typ: true}, fset: token.NewFileSet(), build: build.Default,
		dirs: map[string][]string{}, files: map[string]*goSource{}, pkgs: map[string]*types.Package{}}
	for _, r := range records {
		if strings.HasSuffix(r.Path, ".go") && filepath.IsLocal(filepath.FromSlash(r.Path)) {
			l.dirs[path.Dir(r.Path)] = append(l.dirs[path.Dir(r.Path)], r.Path)
		}
	}
	if l.resolve, err = index.ImportDirs(e.projectDir, goDirsOf(records)); err != nil {
		return nil, err
	}
	importPaths, err := index.LoadGoImportPaths(e.projectDir, goDirsOf(records))
	if err != nil {
		return nil, err
	}
	var fields []fieldOf
	var missing []string
	var lacking store.Element
	// One field question at a time, and collected early: the syntax and the types
	// of hundreds of packages are what it takes.
	fieldMu.Lock()
	defer fieldMu.Unlock()
	defer debug.SetGCPercent(debug.SetGCPercent(30))
	for _, el := range named {
		// The host's build, or the first that takes the declaring file.
		for _, target := range []string{runtime.GOOS + "/" + runtime.GOARCH, "linux/amd64", "windows/amd64", "darwin/arm64", "js/wasm"} {
			l.build.GOOS, l.build.GOARCH, _ = strings.Cut(target, "/")
			l.build.CgoEnabled = true
			if ok, merr := l.build.MatchFile(filepath.Join(e.projectDir, filepath.FromSlash(path.Dir(el.FilePath))), path.Base(el.FilePath)); ok && merr == nil {
				break
			}
		}
		l.files, l.pkgs = map[string]*goSource{}, map[string]*types.Package{}
		f, lacks, ok := l.lookup(el)
		switch {
		case ok && !slices.ContainsFunc(fields, func(g fieldOf) bool { return g.decl == f.decl }):
			fields = append(fields, f)
		case lacks != nil:
			missing, lacking = lacks, el
		}
	}
	if len(fields) == 0 {
		if missing == nil {
			return nil, nil
		}
		return nil, &UnknownSymbolError{Symbol: symbol, said: fmt.Sprintf("%s is declared at %s:%d and has no field or method %s; nearest fields: %s",
			typ, lacking.FilePath, lacking.LineStart, field, strings.Join(missing[:min(len(missing), 5)], ", "))}
	}
	if len(fields) > answeredCandidates {
		for _, f := range fields {
			out.Candidates = append(out.Candidates, f.file+"::"+f.owner+"."+field)
		}
		return []*seedWalk{{out: out, done: true}}, nil
	}
	programs := index.ProgramsOf(ctx, e.st)
	var walks []*seedWalk
	for _, f := range fields {
		t := namedGoType{name: f.owner, dir: path.Dir(f.file), pkg: e.packageName(f.file), file: f.file}
		var known bool
		t.paths, known = importPaths(t.dir)
		l.declFile, l.files, l.pkgs = f.file, map[string]*goSource{}, map[string]*types.Package{}
		sites, seen, err := l.uses(ctx, f, t)
		if err != nil {
			return nil, err
		}
		sites.unverified = sites.unverified || !known
		w := &seedWalk{out: out}
		w.out.Seed, w.out.Depth = f.file+"::"+f.owner+"."+field, 0
		w.out.Declared = f.decl + " field " + f.owner + "." + field + " | " + cutSource(strings.Split(string(l.files[f.file].src), "\n")[f.at.Line-1])
		for _, r := range sites.rows {
			w.rows = append(w.rows, *r)
		}
		for at := range sites.possible {
			from, _ := splitSite(at)
			if sites.lines[at] || !keep(from) || !programs.LinksSource(from, l.files[from].src, f.file) {
				delete(sites.possible, at)
			}
		}
		w.missed = e.listSites(unresolvedSites{Unverified: sites.unverified}, sites.possible)
		if w.missed.Total == 0 {
			if w.missed.Unsearched, err = e.fieldUnsearched(ctx, l, f, seen, keep); err != nil {
				return nil, err
			}
			w.missed.Unverified = w.missed.Unverified || w.missed.Unsearched != ""
		}
		walks = append(walks, w)
	}
	return walks, nil
}

// fieldUnsearched names the files outside the index that may use the field: what
// "complete" also needs, as for a type.
func (e *Engine) fieldUnsearched(ctx context.Context, l *goLoader, f fieldOf, seen map[string]bool,
	keep func(string) bool) (string, error) {
	names := append(slices.Sorted(maps.Keys(l.names)), l.name)
	tree, err := e.vendorTree(ctx, keep)
	if err != nil {
		return "", err
	}
	if len(tree.files) > 0 && token.IsExported(l.name) {
		var mu sync.Mutex
		var hit []string
		err = e.read(ctx, tree, []string{f.file}, names, func(file string, src []byte, specs []string, _ bool) {
			if src != nil && l.spells(src) && slices.ContainsFunc(specs, func(s string) bool { dir, ok := l.resolve(s); return ok && seen[dir] }) {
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
