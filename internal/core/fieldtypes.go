package core

// The typing half of "who uses Type.field": go/types over the project's own
// packages, every other import left unknown. A place whose value is not typed is
// possible; only a typed one is certain or dropped. It runs apart from the
// process that serves (FieldRunner): go/types can run without end, or past any
// amount of memory, on a few lines of generic code.

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/build"
	"go/build/constraint"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"io/fs"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/pathguard"
)

// FieldRunner types the places of struct fields. The composition root gives one
// that runs FieldUses in a child process with a time and a memory bound.
type FieldRunner func(context.Context, FieldRequest) (FieldReply, error)

// FieldRequest asks for the places of the field Name, asked of the type Type.
type FieldRequest struct {
	Root       string
	Files      []string // the Go files of the project, its new ones included
	Name, Type string
	Decls      []FieldDecl
}

// FieldDecl is one declaration of the field: the file and line, and the struct
// type that declares it.
type FieldDecl struct {
	File, Owner string
	Line        int
	Offset      int      // of the name in File
	Fields      []string // of the struct, in order
	Index       int      // of the field among them
}

// FieldReply is the places of each declaration asked, in order.
type FieldReply struct{ Fields []FieldPlaces }

// FieldPlaces is what the sources say of one declaration.
type FieldPlaces struct {
	Rows       []Relation
	Possible   map[string]string // "file:line" -> source
	Unverified bool
	Unread     string   // why a file was not read
	Seen       []string // the package directories read
	Names      []string // the type and the types made of it
}

// FieldUses types the places of each declaration of req.
func FieldUses(ctx context.Context, req FieldRequest) (FieldReply, error) {
	var out FieldReply
	dirs := map[string][]string{}
	goDirs := map[string]bool{}
	for _, f := range req.Files {
		dirs[path.Dir(f)] = append(dirs[path.Dir(f)], f)
		goDirs[path.Dir(f)] = true
	}
	resolve, err := index.ImportDirs(req.Root, goDirs)
	if err != nil {
		return out, err
	}
	importPaths, err := index.LoadGoImportPaths(req.Root, goDirs)
	if err != nil {
		return out, err
	}
	for _, d := range req.Decls {
		l := &goLoader{ctx: ctx, reader: &Engine{projectDir: req.Root}, root: req.Root, name: req.Name, typ: req.Type, dirs: dirs, resolve: resolve,
			declFile: d.File, fset: token.NewFileSet(), files: map[string]*goSource{}, pkgs: map[string]*types.Package{}}
		src := l.read(d.File)
		l.target(src, d.File)
		if !bytes.HasPrefix(src[min(d.Offset, len(src)):], []byte(req.Name)) {
			out.Fields = append(out.Fields, FieldPlaces{Unverified: true, Unread: cmp.Or(l.unread, "the declaration moved")})
			continue
		}
		t := namedGoType{name: d.Owner, dir: path.Dir(d.File), pkg: l.reader.packageName(d.File), file: d.File}
		var known bool
		t.paths, known = importPaths(t.dir)
		sites, seen := l.uses(d, t)
		places := FieldPlaces{Possible: map[string]string{}, Unverified: sites.unverified || !known || l.unread != "", Unread: l.unread,
			Seen: seen}
		for node, site := range sites.open {
			if !sites.sure[node] {
				places.Possible[site[0]] = site[1]
			}
		}
		for _, r := range sites.rows {
			places.Rows = append(places.Rows, *r)
		}
		for name := range l.names {
			places.Names = append(places.Names, name)
		}
		slices.Sort(places.Names)
		out.Fields = append(out.Fields, places)
	}
	return out, ctx.Err()
}

// goLoader parses and type-checks the packages of the project, once each.
type goLoader struct {
	ctx             context.Context
	reader          *Engine
	root, name, typ string // the field asked for, and the type it was asked of
	fset            *token.FileSet
	dirs            map[string][]string // package directory -> its Go files
	resolve         func(imp, from string) []string
	build           build.Context
	declFile        string
	names           map[string]bool // the type and the types made of it: aliases, containers
	twins           map[string]bool // other structs of the same field names: conversions reach them
	via             map[string]bool // what a struct with no name of those fields is declared in
	home            namedGoType
	files           map[string]*goSource
	pkgs            map[string]*types.Package // nil while being checked

	mu     sync.Mutex // guards unread
	unread string
}

// read is the text of a project file. One that is there and cannot be read
// leaves the answer open.
func (l *goLoader) read(file string) []byte {
	src, err := l.reader.readFile(file)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		l.mu.Lock()
		defer l.mu.Unlock()
		l.unread = file + " was not read: " + pathguard.Why(err)
	}
	return src
}

// match reports that the build the types are read for takes the file.
func (l *goLoader) match(file string, src []byte) bool {
	// The build rule is read from the source at hand, not from the file again.
	ctxt := l.build
	ctxt.OpenFile = func(string) (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(src)), nil }
	ok, err := ctxt.MatchFile(filepath.Join(l.root, filepath.FromSlash(path.Dir(file))), path.Base(file))
	return ok && err == nil
}

// target sets the build the types are read for: the host's, else the first that
// takes the declaring file, with the tags its rule asks for.
func (l *goLoader) target(src []byte, file string) {
	l.build = build.Default
	l.build.CgoEnabled, l.build.BuildTags = true, ruleTags(src)
	for _, target := range []string{runtime.GOOS + "/" + runtime.GOARCH, "linux/amd64", "windows/amd64", "darwin/arm64", "js/wasm"} {
		l.build.GOOS, l.build.GOARCH, _ = strings.Cut(target, "/")
		if l.match(file, src) {
			return
		}
	}
}

var platformTag = regexp.MustCompile(`^(aix|android|darwin|dragonfly|freebsd|illumos|ios|js|linux|netbsd|openbsd|plan9|solaris|wasip1|windows|unix|386|amd64|arm|arm64|loong64|mips\w*|ppc64\w*|riscv64|s390x|wasm|cgo|gc|gccgo|go1\.\d+)$`)

// ruleTags is the tags of the project's own that the build rule of src wants set.
func ruleTags(src []byte) (tags []string) {
	head, _, _ := bytes.Cut(src, []byte("\npackage "))
	for line := range bytes.SplitSeq(head, []byte("\n")) {
		if !constraint.IsGoBuild(string(line)) {
			continue
		}
		expr, err := constraint.Parse(string(line))
		if err != nil {
			continue
		}
		var walk func(x constraint.Expr)
		walk = func(x constraint.Expr) {
			switch x := x.(type) {
			case *constraint.TagExpr:
				if !platformTag.MatchString(x.Tag) {
					tags = append(tags, x.Tag)
				}
			case *constraint.AndExpr:
				walk(x.X)
				walk(x.Y)
			case *constraint.OrExpr:
				walk(x.X)
			}
		}
		walk(expr)
	}
	return tags
}

type goSource struct {
	ast    *ast.File // nil when nothing of it could be read
	src    []byte
	built  bool // taken by the build the types are read for
	broken bool
}

// load parses the files of dir. A function body that does not spell the field
// cannot hold a use of it, and is dropped.
func (l *goLoader) load(dir string) (out []*goSource) {
	var fresh []string
	for _, file := range l.dirs[dir] {
		if l.files[file] == nil {
			fresh = append(fresh, file)
		}
	}
	parsed := make([]*goSource, len(fresh))
	sideBySide(l.ctx, len(fresh), func(i int) {
		file := fresh[i]
		s := &goSource{src: l.read(file)}
		if s.src != nil {
			s.built = file == l.declFile || l.match(file, s.src)
			var err error
			s.ast, err = parser.ParseFile(l.fset, file, s.src, parser.SkipObjectResolution)
			s.broken = err != nil
			if s.ast != nil {
				l.trim(s)
			}
		}
		parsed[i] = s
	})
	for i, s := range parsed {
		if s != nil {
			l.files[fresh[i]] = s
		}
	}
	for _, file := range l.dirs[dir] {
		if s := l.files[file]; s != nil && s.src != nil {
			out = append(out, s)
		}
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

func (l *goLoader) spells(src []byte) bool { return spellsField(src, l.name, l.names, l.twins, l.via) }

// spellsField reports that src may use the field: by its name, where a literal
// of its type, which gives the values without names, may be written, or where a
// value may move to or from a struct of the same fields.
func spellsField(src []byte, name string, names, twins, via map[string]bool) bool {
	if bytes.Contains(src, []byte(name)) {
		return true
	}
	for n := range names {
		if opens(src, n, "{[](") {
			return true
		}
	}
	for n := range twins {
		if opens(src, n, "([") {
			return true
		}
	}
	for n := range via {
		if opens(src, n, "(=:[{,<") {
			return true
		}
	}
	return false
}

// opens reports that src writes name followed by one of after, or as the last
// word of the type of a conversion.
func opens(src []byte, name, after string) bool {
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
		if len(rest) > 0 && (strings.IndexByte(after, rest[0]) >= 0 || bytes.HasPrefix(rest, []byte(")("))) {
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

// fieldIdents is the fields of st, one identifier each.
func fieldIdents(st *ast.StructType) (ids []*ast.Ident) {
	for _, f := range st.Fields.List {
		if len(f.Names) > 0 {
			ids = append(ids, f.Names...)
		} else if id := embeddedIdent(f.Type); id != nil {
			ids = append(ids, id)
		}
	}
	return ids
}

// lookalikes reads src for structs with the fields of f. named is the other types
// declared as one: a value can be converted between them and its struct. via is
// what a struct with no name of those fields is declared in (a function, a
// variable, a field): a value can be given to it or taken from it where neither
// type is spelled.
func lookalikes(file string, src []byte, f FieldDecl) (named, via []string) {
	if !bytes.Contains(src, []byte("struct")) || slices.ContainsFunc(f.Fields, func(n string) bool { return !bytes.Contains(src, []byte(n)) }) {
		return nil, nil
	}
	fset := token.NewFileSet()
	a, _ := parser.ParseFile(fset, file, src, parser.SkipObjectResolution)
	if a == nil {
		return nil, nil
	}
	alike := func(st *ast.StructType) bool {
		return slices.EqualFunc(fieldIdents(st), f.Fields, func(id *ast.Ident, n string) bool { return id.Name == n })
	}
	var find func(root ast.Node, names []string)
	find = func(root ast.Node, names []string) {
		ast.Inspect(root, func(n ast.Node) bool {
			var members *ast.FieldList
			switch n := n.(type) {
			case *ast.StructType:
				if alike(n) {
					via = append(via, names...)
				}
				members = n.Fields
			case *ast.InterfaceType:
				members = n.Methods
			default:
				return true
			}
			for _, m := range members.List {
				within := slices.Clip(names)
				for _, id := range m.Names {
					within = append(within, id.Name)
				}
				find(m.Type, within)
			}
			return false
		})
	}
	for _, d := range a.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			// A struct of the body is seen where its values are: the signature is what others reach.
			find(d.Type, []string{d.Name.Name})
		case *ast.GenDecl:
			for _, spec := range d.Specs {
				switch spec := spec.(type) {
				case *ast.ValueSpec:
					find(spec, []string{spec.Names[0].Name})
				case *ast.TypeSpec:
					st, ok := spec.Type.(*ast.StructType)
					if !ok {
						find(spec.Type, []string{spec.Name.Name})
						continue
					}
					if ids := fieldIdents(st); alike(st) && (file != f.File || fset.PositionFor(ids[f.Index].Pos(), false).Offset != f.Offset) {
						named = append(named, spec.Name.Name)
					}
					for _, m := range st.Fields.List {
						within := []string{spec.Name.Name}
						for _, id := range m.Names {
							within = append(within, id.Name)
						}
						find(m.Type, within)
					}
				}
			}
		}
	}
	return named, via
}

// Import is the package of an import path as another package sees it.
func (l *goLoader) Import(spec string) (*types.Package, error) { return l.ImportFrom(spec, ".", 0) }

// ImportFrom is Import for a file of the directory from. A path that names more
// than one package is left unknown: nothing through it is certain.
func (l *goLoader) ImportFrom(spec, from string, _ types.ImportMode) (*types.Package, error) {
	dirs := l.resolve(spec, from)
	if len(dirs) != 1 {
		return nil, fmt.Errorf("%s is not one package of the project", spec)
	}
	return l.pkg(dirs[0])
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
	return l.pkgs[dir], nil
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
		Selections: map[*ast.SelectorExpr]*types.Selection{}}
	files := make([]*ast.File, len(unit))
	for i, s := range unit {
		files[i] = s.ast
	}
	l.check(dir, files, info)
	return info
}

func (l *goLoader) is(v types.Object, f FieldDecl) bool {
	field, ok := v.(*types.Var)
	if !ok || !field.IsField() {
		return false
	}
	at := l.fset.PositionFor(field.Origin().Pos(), false)
	return at.Filename == f.File && at.Offset == f.Offset
}

// holds reports that a value of t, or what it points to, has the field itself.
func (l *goLoader) holds(t types.Type, f FieldDecl) bool {
	if t == nil {
		return false
	}
	st, ok := deref(t).Underlying().(*types.Struct)
	if !ok {
		return false
	}
	for i := range st.NumFields() {
		if l.is(st.Field(i), f) {
			return true
		}
	}
	return false
}

// unnamedTwin reports that t is a struct with no name and the fields of f: its
// values may be given wherever the type of the field is wanted.
func (l *goLoader) unnamedTwin(t types.Type, f FieldDecl) bool {
	if t == nil || l.holds(t, f) {
		return false
	}
	st, ok := types.Unalias(deref(types.Unalias(t))).(*types.Struct)
	if !ok || st.NumFields() != len(f.Fields) {
		return false
	}
	for i, n := range f.Fields {
		if st.Field(i).Name() != n {
			return false
		}
	}
	return true
}

// opaque reports that st embeds, at some depth, a type that is not known.
func opaque(st *types.Struct, seen map[*types.Struct]bool) bool {
	seen[st] = true
	for i := range st.NumFields() {
		if v := st.Field(i); v.Embedded() {
			t := deref(v.Type())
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
func (l *goLoader) exposes(p *types.Package, f FieldDecl) bool {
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
	rows map[[3]string]*Relation // file, enclosing declaration, reads or writes
	// open is the uses no type settled, by node: its "file:line" and source.
	// sure is the nodes that one did, in this build or another.
	open       map[[2]token.Pos][2]string
	sure       map[[2]token.Pos]bool
	unverified bool
}

// scan reads the uses in one file; info is nil where the file is not typed.
func (l *goLoader) scan(s *goSource, info *types.Info, f FieldDecl, out *fieldSites) {
	if s.ast == nil || !l.spells(s.src) {
		out.unverified = out.unverified || s.broken && l.spells(s.src)
		return
	}
	out.unverified = out.unverified || s.broken
	typed := info != nil
	if !typed {
		info = &types.Info{}
	}
	file := l.fset.PositionFor(s.ast.Package, false).Filename
	from := path.Dir(file)
	lines := strings.Split(string(s.src), "\n")
	writes := map[ast.Expr]bool{}
	decl := ""
	add := func(n ast.Node, certain, write bool) {
		line := l.fset.PositionFor(n.Pos(), false).Line
		if line < 1 || line > len(lines) {
			return
		}
		node := [2]token.Pos{n.Pos(), n.End()}
		if !certain {
			out.open[node] = [2]string{file + ":" + strconv.Itoa(line), strings.Clone(cutSource(lines[line-1]))}
			return
		}
		rel := "reads"
		if write {
			rel = "writes"
		}
		key := [3]string{file, decl, rel}
		if out.rows[key] == nil {
			out.rows[key] = &Relation{File: file, Symbol: file + "::" + decl, Rel: rel, Depth: 1,
				build: index.Constraint(file, s.src), built: true}
		}
		if r := out.rows[key]; !slices.Contains(r.Lines, line) {
			r.Lines, r.Source = append(r.Lines, line), append(r.Source, strings.Clone(cutSource(lines[line-1])))
		}
		out.sure[node] = true
	}
	structOf := func(lit *ast.CompositeLit) (*types.Struct, bool) {
		t := info.Types[lit].Type
		if t == nil {
			return nil, false
		}
		t = deref(t)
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
		return len(l.resolve(p.Imported().Path(), from)) == 0 && !l.home.imports(p.Imported().Path())
	}
	// A conversion copies the field and need not spell it or its type.
	conversion := func(n *ast.CallExpr) {
		if !typed {
			if name := embeddedName(n.Fun); l.names[name] || l.twins[name] {
				add(n, false, false)
			}
			return
		}
		to, ok := info.Types[n.Fun]
		if !ok || !to.IsType() {
			return
		}
		from := info.Types[n.Args[0]].Type
		if b, ok := from.(*types.Basic); ok && (b.Kind() == types.UntypedNil || b.Kind() == types.UnsafePointer) {
			return
		}
		if l.holds(to.Type, f) != l.holds(from, f) {
			add(n, false, false)
		}
	}
	literal := func(n *ast.CompositeLit) {
		st, known := structOf(n)
		// The fields of a struct with no name are its own, and its values may
		// be given where the type is wanted.
		twin := l.unnamedTwin(info.Types[n].Type, f)
		for i, elt := range n.Elts {
			kv, keyed := elt.(*ast.KeyValueExpr)
			if !keyed {
				switch {
				case twin && i == f.Index:
					add(elt, false, false)
				case st != nil && i < st.NumFields() && l.is(st.Field(i), f):
					add(elt, true, true)
				// Of a literal whose type is not read, the field is a guess.
				case !known && (n.Type == nil || l.names[embeddedName(n.Type)]):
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
			case twin:
				add(key, false, false)
			case obj != nil || external(n.Type):
			case !known || st != nil:
				add(key, false, false)
			}
		}
	}
	// A value moves between the type and a struct with no name of the same
	// fields without a conversion.
	flow := func(at ast.Node, want, got types.Type) {
		if want != nil && got != nil && (l.holds(want, f) && l.unnamedTwin(got, f) || l.unnamedTwin(want, f) && l.holds(got, f)) {
			add(at, false, false)
		}
	}
	// assign pairs what is wanted with the values given, one call's results included.
	assign := func(want []types.Type, values []ast.Expr) {
		var results *types.Tuple
		if len(values) == 1 {
			results, _ = info.TypeOf(values[0]).(*types.Tuple)
		}
		for i, w := range want {
			switch {
			case results != nil && i < results.Len():
				flow(values[0], w, results.At(i).Type())
			case results == nil && i < len(values):
				flow(values[i], w, info.TypeOf(values[i]))
			}
		}
	}
	typesOf := func(exprs []ast.Expr) (out []types.Type) {
		for _, x := range exprs {
			out = append(out, info.TypeOf(x))
		}
		return out
	}
	returns := func(sig *ast.FuncType, body *ast.BlockStmt) {
		if sig.Results == nil || body == nil {
			return
		}
		var want []types.Type
		for _, r := range sig.Results.List {
			for range max(len(r.Names), 1) {
				want = append(want, info.TypeOf(r.Type))
			}
		}
		ast.Inspect(body, func(n ast.Node) bool {
			if r, ok := n.(*ast.ReturnStmt); ok {
				assign(want, r.Results)
			}
			_, inner := n.(*ast.FuncLit)
			return !inner
		})
	}
	arguments := func(n *ast.CallExpr) {
		fun := info.TypeOf(n.Fun)
		if fun == nil {
			return
		}
		sig, ok := fun.Underlying().(*types.Signature)
		if !ok || sig.Params().Len() == 0 {
			return
		}
		count, last := len(n.Args), sig.Params().Len()-1
		if count == 1 {
			if results, ok := info.TypeOf(n.Args[0]).(*types.Tuple); ok {
				count = results.Len()
			}
		}
		want := make([]types.Type, count)
		for i := range want {
			if i > last && !sig.Variadic() {
				continue
			}
			want[i] = sig.Params().At(min(i, last)).Type()
			if s, ok := want[i].Underlying().(*types.Slice); ok && sig.Variadic() && i >= last && !n.Ellipsis.IsValid() {
				want[i] = s.Elem()
			}
		}
		assign(want, n.Args)
	}
	elements := func(n *ast.CompositeLit) {
		t := info.TypeOf(n)
		if t == nil {
			return
		}
		for i, elt := range n.Elts {
			value := elt
			kv, keyed := elt.(*ast.KeyValueExpr)
			if keyed {
				value = kv.Value
			}
			var want types.Type
			switch u := deref(t).Underlying().(type) {
			case *types.Struct:
				if !keyed && i < u.NumFields() {
					want = u.Field(i).Type()
				} else if keyed {
					if id, ok := kv.Key.(*ast.Ident); ok && info.Uses[id] != nil {
						want = info.Uses[id].Type()
					}
				}
			case *types.Map:
				want = u.Elem()
				if keyed {
					flow(kv.Key, u.Key(), info.TypeOf(kv.Key))
				}
			case *types.Slice:
				want = u.Elem()
			case *types.Array:
				want = u.Elem()
			}
			flow(value, want, info.TypeOf(value))
		}
	}
	visit := func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.AssignStmt:
			for _, x := range n.Lhs {
				writes[ast.Unparen(x)] = true
			}
			if n.Tok == token.ASSIGN {
				assign(typesOf(n.Lhs), n.Rhs)
			}
		case *ast.ValueSpec:
			if n.Type != nil {
				assign(slices.Repeat([]types.Type{info.TypeOf(n.Type)}, len(n.Names)), n.Values)
			}
		case *ast.SendStmt:
			if c := info.TypeOf(n.Chan); c != nil {
				if ch, ok := c.Underlying().(*types.Chan); ok {
					flow(n.Value, ch.Elem(), info.TypeOf(n.Value))
				}
			}
		case *ast.FuncDecl:
			returns(n.Type, n.Body)
		case *ast.FuncLit:
			returns(n.Type, n.Body)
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
		case *ast.CallExpr:
			if len(n.Args) == 1 {
				conversion(n)
			}
			arguments(n)
		case *ast.CompositeLit:
			literal(n)
			elements(n)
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
func (l *goLoader) uses(f FieldDecl, t namedGoType) (out *fieldSites, seen []string) {
	out = &fieldSites{rows: map[[3]string]*Relation{}, open: map[[2]token.Pos][2]string{}, sure: map[[2]token.Pos]bool{}}
	home := path.Dir(t.file)
	exported := token.IsExported(l.name)
	importers := map[string][]string{}
	unfound := map[string]bool{}   // imports with a path that no directory was found for
	twoWays := map[string]string{} // directory -> a path that names it or another
	var decls [][2]string
	var twins []string
	l.via = map[string]bool{}
	var mu sync.Mutex
	l.home = t
	for dir, files := range l.dirs {
		if !exported && dir != home {
			continue
		}
		sideBySide(l.ctx, len(files), func(i int) {
			src := l.read(files[i])
			if src == nil {
				return
			}
			made := typeDecls(src)
			twin, via := lookalikes(files[i], src, f)
			var specs []*ast.ImportSpec
			// Of a file that does not parse, the imports read so far count.
			if a, _ := parser.ParseFile(token.NewFileSet(), files[i], src, parser.ImportsOnly); a != nil && exported {
				specs = a.Imports
			}
			mu.Lock()
			defer mu.Unlock()
			decls, twins = append(decls, made...), append(twins, twin...)
			for _, n := range via {
				l.via[n] = true
			}
			for _, s := range specs {
				spec, uerr := strconv.Unquote(s.Path.Value)
				to := l.resolve(spec, dir)
				if len(to) == 0 && uerr == nil && strings.Contains(spec, "/") {
					if t.imports(spec) {
						to = []string{t.dir}
					} else {
						unfound[spec] = true
					}
				}
				for _, at := range to {
					importers[at] = append(importers[at], dir)
					if len(to) > 1 {
						twoWays[at] = spec
					}
				}
			}
		})
	}
	l.names, l.twins = typeNames(decls, l.typ, t.name), map[string]bool{}
	if len(twins) > 0 {
		l.twins = typeNames(decls, twins...)
	}
	queue, read := []string{home}, map[string]bool{}
	for len(queue) > 0 && l.ctx.Err() == nil {
		from := queue[0]
		queue = queue[1:]
		for _, dir := range append([]string{from}, importers[from]...) {
			// The home package is read first; another may be both an importer
			// of it and one that hands it on.
			if read[dir] || dir == home && from != home {
				continue
			}
			read[dir], seen = true, append(seen, dir)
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
				if p, err := l.pkg(dir); err == nil && l.exposes(p, f) {
					queue = append(queue, dir)
				}
			}
		}
	}
	for _, dir := range seen {
		if spec := twoWays[dir]; spec != "" {
			l.unread = "two modules declare " + spec
		}
	}
	// A project package imported by a path that was not read has no importers.
	for spec := range unfound {
		for _, dir := range seen {
			out.unverified = out.unverified || strings.HasSuffix("/"+dir, "/"+spec) || strings.HasSuffix(spec, "/"+dir)
		}
	}
	return out, seen
}
