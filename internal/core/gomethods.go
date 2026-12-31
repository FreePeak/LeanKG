package core

import (
	"cmp"
	"context"
	"fmt"
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"go/types"
	"maps"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/FreePeak/LeanKG/internal/graph"
	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/store"
)

// The method sets of the Go code of an index, as one query reads them:
// declarations are parsed from element content, and the names of a signature
// are resolved by the imports of the file that writes it. A package is its
// directory ("unit"): a test file has a unit of its own, so that its methods
// add nothing to a type the build sees, and so has a program of its own.
type goSet struct {
	e        *Engine
	ctx      context.Context
	programs *index.Programs
	dirOf    func(imp, from string) []string
	named    map[string][]store.Element
	units    map[string]map[string][]store.Element // named, by the unit of the file
	byTarget map[string]map[string][]goType        // aliasedAs, then by the key each stands for
	byEmbed  map[string]*embedding                 // by embedded name
	// The types that write a name after a package, by the name.
	byQualified map[string]*embedding
	texts       map[string][]store.Element
	imports     map[string]map[string]string
	aliases     map[string]goSig             // "unit name" to what the name stands for
	sources     map[string][]string          // the Go files of a directory, tests left out
	clauses     map[string][]string          // the package names of a directory
	clause      map[string]string            // the package clause of a test file
	guessed     map[string]map[string]string // imports by the end of their path
	dots        map[string][]string          // the directories a file dot-imports
	dirsOf      map[[2]string][]string       // by the directory of a file and what it imports

	stored    store.GoUseStore           // nil unless it holds the uses of every Go file
	aliasedAs map[string][]goType        // alias declarations, by the name they stand for
	isAlias   map[string]bool            // the alias declarations, by "file name"
	fields    map[string]map[string]bool // the field names of an embedding struct, by "unit name"
	reads     qnReads                    // the elements of a file, read once
	goTypes   []store.Element            // every Go type, once readTypes has run
	qualified map[string][]store.Element // those that write a package's name, by the name
	// Read once per query: many types share a name, and each method walks them.
	specs      map[string]*ast.TypeSpec
	embeds     map[string][]goType // by embedded name
	bareBy     map[string][]string
	embeddedBy map[goEmbedder][]goEmbedder

	byQN  map[string]store.Element
	users map[string][]goType // the types whose declaration names a type
	// unread says what of the embedding could not be followed.
	unread string
	lost   notRead // the files that could not be read
	err    error
}

func (e *Engine) newGoSet(ctx context.Context) (*goSet, error) {
	records, err := e.st.Files(ctx)
	if err != nil {
		return nil, err
	}
	dirs, sources := map[string]bool{}, map[string][]string{}
	for _, f := range records {
		if path.Ext(f.Path) != ".go" {
			continue
		}
		dir := path.Dir(f.Path)
		dirs[dir] = true
		if !strings.HasSuffix(f.Path, "_test.go") {
			sources[dir] = append(sources[dir], f.Path)
		}
	}
	dirOf, err := index.ImportDirs(e.projectDir, dirs)
	if err != nil {
		return nil, err
	}
	g := &goSet{e: e, ctx: ctx, programs: index.ProgramsOf(ctx, e.st), dirOf: dirOf,
		clause: map[string]string{}, units: map[string]map[string][]store.Element{}, byTarget: map[string]map[string][]goType{}, byEmbed: map[string]*embedding{}, byQualified: map[string]*embedding{},
		named: map[string][]store.Element{}, texts: map[string][]store.Element{},
		imports: map[string]map[string]string{}, aliases: map[string]goSig{},
		sources: sources, clauses: map[string][]string{}, guessed: map[string]map[string]string{}, dots: map[string][]string{}, dirsOf: map[[2]string][]string{},
		byQN: map[string]store.Element{}, users: map[string][]goType{},
		specs: map[string]*ast.TypeSpec{}, embeds: map[string][]goType{}, bareBy: map[string][]string{},
		embeddedBy: map[goEmbedder][]goEmbedder{}, reads: e.graphReads(), fields: map[string]map[string]bool{},
		aliasedAs: map[string][]goType{}, isAlias: map[string]bool{}}
	if st, ok := e.st.(store.GoUseStore); ok {
		all, err := e.allRecorded(ctx, st)
		if err != nil {
			return nil, err
		}
		if all {
			g.stored = st
		}
	}
	return g, nil
}

// unit is the package of file. The test files of a directory are two more
// packages: the in-package tests, which see the package, and name_test, which
// only imports it.
func (g *goSet) unit(file string) string {
	u := g.programs.Unit(file)
	if u == file || !strings.HasSuffix(file, "_test.go") {
		return u
	}
	if strings.HasSuffix(g.clauseIn(file), "_test") {
		return u + externalUnit
	}
	return u + testUnit
}

const testUnit, externalUnit = "#t", "#x"

// imported is the unit of the package in dir that gives name to file: the
// _test package of dir also sees what the in-package tests export.
func (g *goSet) imported(file, dir, name string) string {
	if g.unit(file) == dir+externalUnit {
		if _, ok := g.lookup(dir, name); !ok {
			return dir + testUnit
		}
	}
	return dir
}

// find is every element named name. A failed read is kept in g.err.
func (g *goSet) find(name string) []store.Element {
	els, ok := g.named[name]
	if !ok && g.err == nil {
		els, g.err = g.e.st.FindNamed(g.ctx, name)
		g.named[name] = els
	}
	return els
}

// inUnit is the Go elements called name of unit: many packages share a name, so
// they are sorted out once.
func (g *goSet) inUnit(name, unit string) []store.Element {
	units, ok := g.units[name]
	if !ok {
		units = map[string][]store.Element{}
		for _, el := range g.find(name) {
			if el.Name == name && el.Language == "go" {
				u := g.unit(el.FilePath)
				units[u] = append(units[u], el)
			}
		}
		g.units[name] = units
	}
	return units[unit]
}

// content is the source text the index holds for el.
func (g *goSet) content(el store.Element) string {
	els, ok := g.texts[el.FilePath]
	if !ok && g.err == nil {
		els, g.err = g.e.st.ElementsInFile(g.ctx, el.FilePath)
		g.texts[el.FilePath] = els
	}
	for _, c := range els {
		if c.QualifiedName == el.QualifiedName {
			return c.Content
		}
	}
	return ""
}

// lookup is the type called name of unit; a test unit also sees the types of
// its package.
func (g *goSet) lookup(unit, name string) (store.Element, bool) {
	for {
		for _, el := range g.inUnit(name, unit) {
			if el.ElementType == "type" {
				return el, true
			}
		}
		base, test := strings.CutSuffix(unit, testUnit)
		if !test {
			return store.Element{}, false
		}
		unit = base
	}
}

// clauseIn is the package clause of file, "" when it cannot be read.
func (g *goSet) clauseIn(file string) string {
	name, ok := g.clause[file]
	if !ok {
		src, err := g.e.readFile(file)
		g.lost.add(file, err)
		if err == nil {
			if f, err := parser.ParseFile(token.NewFileSet(), file, src, parser.PackageClauseOnly); err == nil {
				name = f.Name.Name
			}
		}
		g.clause[file] = name
	}
	return name
}

// built is the declaration of el, of those one package declares under its name,
// that the build of this machine reads.
func (g *goSet) built(el store.Element) store.Element {
	if g.e.projectDir == "" {
		return el
	}
	var all []store.Element
	for _, c := range g.inUnit(el.Name, g.unit(el.FilePath)) {
		if c.ElementType == el.ElementType &&
			c.ParentQualified == el.ParentQualified && symbolOf(c.QualifiedName) == symbolOf(el.QualifiedName) {
			all = append(all, c)
		}
	}
	if len(all) < 2 {
		return el
	}
	for _, c := range all {
		dir, name := filepath.Split(filepath.Join(g.e.projectDir, filepath.FromSlash(c.FilePath)))
		if ok, err := build.Default.MatchFile(dir, name); err == nil && ok {
			return c
		}
	}
	return el
}

// stands reports that this machine's build reads the declaration el of a type,
// or that no build declares the type otherwise. The elements of readTypes have no
// qualified name: the file tells them.
func (g *goSet) stands(el store.Element) bool {
	for _, c := range g.inUnit(el.Name, g.unit(el.FilePath)) {
		if c.ElementType == "type" && c.FilePath == el.FilePath && (el.QualifiedName == "" || c.QualifiedName == el.QualifiedName) {
			return g.built(c).FilePath == el.FilePath
		}
	}
	return true
}

func symbolOf(qn string) string {
	_, sym, _ := strings.Cut(qn, "::")
	return sym
}

// declaredIn is the type called name that file declares, or else the package
// of file does.
func (g *goSet) declaredIn(file, name string) (store.Element, bool) {
	for _, el := range g.inUnit(name, g.unit(file)) {
		if el.ElementType == "type" && el.FilePath == file {
			return el, true
		}
	}
	return g.lookup(g.unit(file), name)
}

// spec is the declaration of the type el.
func (g *goSet) spec(el store.Element) (*ast.TypeSpec, bool) {
	ts, ok := g.specs[el.QualifiedName]
	if !ok {
		ts = g.parseSpec(el)
		g.specs[el.QualifiedName] = ts
	}
	return ts, ts != nil
}

func (g *goSet) parseSpec(el store.Element) *ast.TypeSpec {
	if ts := declOf(g.content(el), el.Name); ts != nil {
		return ts
	}
	// Content past the index's size cap is clipped: read the file itself.
	if g.e.projectDir == "" {
		return nil
	}
	whole, err := g.e.readFile(el.FilePath)
	if err != nil {
		g.lost.add(el.FilePath, err)
		return nil
	}
	f, err := parser.ParseFile(token.NewFileSet(), el.FilePath, whole, parser.SkipObjectResolution)
	if err != nil {
		return nil
	}
	return typeSpecNamed(f, el.Name)
}

// declOf is the type called name in src, the text of one declaration: alone, or
// a line of a group, which may open or close the group.
func declOf(src, name string) *ast.TypeSpec {
	for _, form := range []string{"package p\n%s", "package p\ntype (\n%s\n)", "package p\n%s\n)", "package p\ntype (\n%s"} {
		f, err := parser.ParseFile(token.NewFileSet(), "", fmt.Sprintf(form, src), parser.SkipObjectResolution)
		if err == nil {
			if ts := typeSpecNamed(f, name); ts != nil {
				return ts
			}
		}
	}
	return nil
}

func typeSpecNamed(f *ast.File, name string) *ast.TypeSpec {
	for _, d := range f.Decls {
		if gd, ok := d.(*ast.GenDecl); ok {
			for _, s := range gd.Specs {
				if ts, ok := s.(*ast.TypeSpec); ok && ts.Name.Name == name {
					return ts
				}
			}
		}
	}
	return nil
}

// importDirs is the directories of the repository that may hold what file
// imports as p: more than one when two modules declare p.
func (g *goSet) importDirs(file, p string) []string {
	if strings.HasPrefix(p, "./") || strings.HasPrefix(p, "../") {
		return []string{path.Join(path.Dir(file), p)}
	}
	key := [2]string{path.Dir(file), p}
	dirs, ok := g.dirsOf[key]
	if !ok {
		dirs = g.dirOf(p, key[0])
		g.dirsOf[key] = dirs
	}
	return dirs
}

// importDir is the one directory of importDirs.
func (g *goSet) importDir(file, p string) (string, bool) {
	if dirs := g.importDirs(file, p); len(dirs) == 1 {
		return dirs[0], true
	}
	return "", false
}

// importPath is the path file imports under the name pkg, false when no import
// has that name for certain.
func (g *goSet) importPath(file, pkg string) (string, bool) {
	p := g.importsOf(file)[pkg]
	return p, p != ""
}

// followPath is importPath for what is followed to a declaration: where the
// name is not certain it is the import whose path ends in it, so that no type
// is lost. The answer must then stay open.
func (g *goSet) followPath(file, pkg string) (p string, certain bool) {
	if p, certain = g.importPath(file, pkg); certain {
		return p, true
	}
	return g.guessed[file][pkg], false
}

// importsOf is the imports of file by the name each has, "" for a name that is
// not certain. An import has, in this order: the name the file writes; for a
// package of the project that of its package clauses; else the guess from the
// end of its path, which holds only where nothing else may have it.
func (g *goSet) importsOf(file string) map[string]string {
	if names, ok := g.imports[file]; ok {
		return names
	}
	names, guessed := map[string]string{}, map[string]string{}
	g.imports[file], g.guessed[file] = names, guessed
	if g.e.projectDir == "" {
		return names
	}
	src, err := g.e.readFile(file)
	g.lost.add(file, err)
	if err != nil {
		return names
	}
	f, err := parser.ParseFile(token.NewFileSet(), file, src, parser.ImportsOnly)
	if err != nil {
		return names
	}
	bind := func(to map[string]string, name, p string) {
		if old, ok := to[name]; ok && old != p {
			p = ""
		}
		to[name] = p
	}
	written, clauses, outside := map[string]string{}, map[string]string{}, map[string]string{}
	doubt := map[string]bool{} // names that a package of unknown name may have
	anyName := false           // one of which not one name is read
	for _, spec := range f.Imports {
		p, _ := strconv.Unquote(spec.Path.Value)
		switch {
		case spec.Name != nil && spec.Name.Name == ".":
			if dir, ok := g.importDir(file, p); ok {
				g.dots[file] = append(g.dots[file], dir)
			}
		case spec.Name != nil:
			written[spec.Name.Name] = p
		default:
			guess := guessName(p)
			guessed[guess] = p
			dirs := g.importDirs(file, p)
			if len(dirs) == 0 {
				bind(outside, guess, p)
				continue
			}
			found := g.packageNames(dirs)
			if len(found) == 1 {
				bind(clauses, found[0], p)
				continue
			}
			anyName = anyName || len(found) == 0
			doubt[guess] = true
			for _, name := range found {
				doubt[name] = true
			}
		}
	}
	for name := range doubt {
		names[name] = ""
	}
	for name, p := range outside {
		if anyName || doubt[name] {
			p = ""
		}
		names[name] = p
	}
	// A file that imports two packages of one name builds nowhere, so a known
	// clause stands.
	maps.Copy(names, clauses)
	maps.Copy(names, written)
	maps.Copy(guessed, written)
	return names
}

// guessName is the package name that the end of the path p suggests.
func guessName(p string) string {
	name := path.Base(p)
	if versionElement.MatchString(name) && strings.Contains(p, "/") {
		name = path.Base(path.Dir(p))
	}
	name, _, _ = strings.Cut(name, ".")
	return name
}

// packageNames is the package names that the directories dirs give.
func (g *goSet) packageNames(dirs []string) []string {
	var names []string
	for _, dir := range dirs {
		names = append(names, g.clausesOf(dir)...)
	}
	slices.Sort(names)
	return slices.Compact(names)
}

// clausesOf is the names in the package clauses of the files of dir that can be
// imported, on whatever system: tests, files no build takes, commands and
// documentation are left out. What this machine builds does not matter.
func (g *goSet) clausesOf(dir string) []string {
	names, seen := g.clauses[dir]
	if seen {
		return names
	}
	for _, file := range g.sources[dir] {
		src, err := g.e.readFile(file)
		g.lost.add(file, err)
		if err != nil || index.NoBuildTakes(file, src) {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), file, src, parser.PackageClauseOnly)
		if err != nil {
			continue
		}
		if name := f.Name.Name; name != "main" && name != "documentation" && !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	g.clauses[dir] = names
	return names
}

// unitOf is the package that declares the bare name written in file: its own,
// else the dot-imported package of the project that does.
func (g *goSet) unitOf(file, name string) string {
	own := g.unit(file)
	if _, ok := g.lookup(own, name); ok || !token.IsExported(name) {
		return own
	}
	g.importsOf(file)
	for _, dir := range g.dots[file] {
		dir = g.imported(file, dir, name)
		if _, ok := g.lookup(dir, name); ok {
			return dir
		}
	}
	return own
}

var versionElement = regexp.MustCompile(`^v\d+$`)

// goSig is a signature as it reads wherever it is written: a declared type by
// its package, aliases followed.
type goSig struct {
	text string
	// opaque holds a type parameter or a name that could not be resolved.
	opaque bool
	// local names a type of the indexed code, which no outside type does. An
	// outside package that imports the project can, and is not looked for.
	local bool
	// generic is the name of a generic alias: its text is what every instance
	// of it stands for.
	generic bool
}

var outsideQualifier = regexp.MustCompile(`\{[^}]*\}`)

// compare is 1 when the two are one signature, -1 when they are not and 0 when
// the index cannot tell.
func (a goSig) compare(b goSig) int {
	switch {
	case a.text == b.text && !a.opaque && !b.opaque:
		return 1
	// Two packages outside the index may declare one type, by an alias.
	case a.opaque || b.opaque || outsideQualifier.ReplaceAllString(a.text, "") == outsideQualifier.ReplaceAllString(b.text, ""):
		return 0
	}
	return -1
}

// typeWriter writes type expressions of one file in their one form.
type typeWriter struct {
	g             *goSet
	file          string
	tparams       map[string]bool
	b             strings.Builder
	opaque, local bool
	depth         int  // aliases followed
	generic       bool // the last declared name written is a generic alias
}

func (g *goSet) signature(ft *ast.FuncType, file string, tparams map[string]bool) goSig {
	w := &typeWriter{g: g, file: file, tparams: tparams}
	w.signature(ft)
	return goSig{text: w.b.String(), opaque: w.opaque, local: w.local}
}

func (w *typeWriter) signature(ft *ast.FuncType) {
	for _, list := range []*ast.FieldList{ft.Params, ft.Results} {
		w.b.WriteByte('(')
		if list != nil {
			for _, f := range list.List {
				for range max(len(f.Names), 1) {
					w.write(f.Type)
					w.b.WriteByte(',')
				}
			}
		}
		w.b.WriteByte(')')
	}
}

// declared writes the type called name of unit.
func (w *typeWriter) declared(unit, name string) {
	el, ok := w.g.lookup(unit, name)
	if !ok {
		// A dot import, or a file the index does not hold: it may be a type
		// that an outside one names too, so it is not local.
		w.opaque = true
		w.b.WriteString(unit + "." + name)
		return
	}
	key := w.g.unit(el.FilePath) + " " + name
	sig, seen := w.g.aliases[key]
	if !seen {
		sig = goSig{text: w.g.unit(el.FilePath) + "." + name, local: true}
		// An alias is local only when what it stands for names a local type.
		if ts, ok := w.g.spec(el); ok && ts.Assign.IsValid() && w.depth < maxAliases {
			inner := &typeWriter{g: w.g, file: el.FilePath, tparams: tparamNames(ts.TypeParams), depth: w.depth + 1}
			inner.write(ts.Type)
			sig = goSig{text: inner.b.String(), opaque: inner.opaque, local: inner.local, generic: ts.TypeParams != nil}
		} else if ok && ts.Assign.IsValid() {
			// The chain is longer than is followed: what it ends in is not known.
			sig.opaque, sig.local = true, false
		}
		// Which of two declarations a build reads is not known here.
		if w.g.aliasAmongTwo(el) {
			sig.opaque, sig.local = true, false
		}
		w.g.aliases[key] = sig
	}
	w.opaque, w.local, w.generic = w.opaque || sig.opaque, w.local || sig.local, sig.generic
	w.b.WriteString(sig.text)
}

// instanceOf writes x, the type of an instance, and reports a generic alias: its
// type arguments then add nothing, and where what it stands for names one of its
// parameters the signature is opaque already.
func (w *typeWriter) instanceOf(x ast.Expr) bool {
	w.generic = false
	w.write(x)
	return w.generic
}

// aliasAmongTwo reports that the package of el declares its name more than once,
// by one build or another, and at least once as an alias.
func (g *goSet) aliasAmongTwo(el store.Element) bool {
	declarations, alias := 0, false
	for _, c := range g.inUnit(el.Name, g.unit(el.FilePath)) {
		if c.ElementType == "type" && c.ParentQualified == el.ParentQualified {
			declarations++
			ts, ok := g.spec(c)
			alias = alias || ok && ts.Assign.IsValid()
		}
	}
	return declarations > 1 && alias
}

const maxAliases = 16

var predeclaredAliases = map[string]string{"byte": "uint8", "rune": "int32", "any": "interface{}"}

// member is the name of a field or method of an unnamed type: an unexported one
// is another in each package.
func (w *typeWriter) member(name string) string {
	if token.IsExported(name) {
		return name
	}
	return path.Dir(w.file) + "." + name
}

func (w *typeWriter) write(x ast.Expr) {
	switch t := x.(type) {
	case *ast.Ident:
		switch {
		case w.tparams[t.Name]:
			w.opaque = true
			w.b.WriteString(t.Name)
		case types.Universe.Lookup(t.Name) != nil:
			if a, ok := predeclaredAliases[t.Name]; ok {
				w.b.WriteString(a)
			} else {
				w.b.WriteString(t.Name)
			}
		default:
			w.declared(w.g.unitOf(w.file, t.Name), t.Name)
		}
	case *ast.SelectorExpr:
		pkg, _ := t.X.(*ast.Ident)
		if pkg != nil {
			if p, ok := w.g.importPath(w.file, pkg.Name); ok {
				if dir, ok := w.g.importDir(w.file, p); ok {
					w.declared(w.g.imported(w.file, dir, t.Sel.Name), t.Sel.Name)
				} else {
					w.opaque = w.opaque || len(w.g.importDirs(w.file, p)) > 1
					w.b.WriteString("{" + p + "}." + t.Sel.Name)
				}
				return
			}
		}
		w.opaque = true
		w.b.WriteString(types.ExprString(t))
	case *ast.StarExpr:
		w.b.WriteByte('*')
		w.write(t.X)
	case *ast.ParenExpr:
		w.write(t.X)
	case *ast.ArrayType:
		w.b.WriteByte('[')
		if t.Len != nil {
			// A named length may be written two ways.
			if _, ok := t.Len.(*ast.BasicLit); !ok {
				w.opaque = true
			}
			w.b.WriteString(types.ExprString(t.Len))
		}
		w.b.WriteByte(']')
		w.write(t.Elt)
	case *ast.Ellipsis:
		w.b.WriteString("...")
		w.write(t.Elt)
	case *ast.MapType:
		w.b.WriteString("map[")
		w.write(t.Key)
		w.b.WriteByte(']')
		w.write(t.Value)
	case *ast.ChanType:
		w.b.WriteString("chan" + strconv.Itoa(int(t.Dir)) + " ")
		w.write(t.Value)
	case *ast.FuncType:
		w.b.WriteString("func")
		w.signature(t)
	case *ast.IndexExpr:
		if w.instanceOf(t.X) {
			return
		}
		w.b.WriteByte('[')
		w.write(t.Index)
		w.b.WriteByte(']')
	case *ast.IndexListExpr:
		if w.instanceOf(t.X) {
			return
		}
		w.b.WriteByte('[')
		for _, i := range t.Indices {
			w.write(i)
			w.b.WriteByte(',')
		}
		w.b.WriteByte(']')
	case *ast.StructType:
		w.b.WriteString("struct{")
		for _, f := range t.Fields.List {
			for _, n := range f.Names {
				w.b.WriteString(w.member(n.Name) + " ")
				w.write(f.Type)
				w.b.WriteByte(';')
			}
			if len(f.Names) == 0 {
				w.write(f.Type)
				w.b.WriteByte(';')
			}
		}
		w.b.WriteByte('}')
	case *ast.InterfaceType:
		// Its members in one order, so that two spellings are one type.
		var members []string
		for _, f := range t.Methods.List {
			inner := &typeWriter{g: w.g, file: w.file, tparams: w.tparams, depth: w.depth}
			if ft, ok := f.Type.(*ast.FuncType); ok && len(f.Names) > 0 {
				inner.b.WriteString(w.member(f.Names[0].Name))
				inner.signature(ft)
			} else {
				inner.write(f.Type)
			}
			w.opaque, w.local = w.opaque || inner.opaque, w.local || inner.local
			members = append(members, inner.b.String())
		}
		slices.Sort(members)
		w.b.WriteString("interface{" + strings.Join(members, ";") + "}")
	default:
		w.opaque = true
		w.b.WriteString(types.ExprString(x))
	}
}

// goMethodSet is what a type must hold to implement an interface.
type goMethodSet struct {
	methods map[string]goSig // by methodKey
	// open says what of the interface could not be read.
	open []string
	// constraint is an interface of a type set, which nothing implements by
	// methods alone.
	constraint bool
}

// methodKey tells methods apart: an unexported name belongs to its package.
func methodKey(unit, name string) string {
	if token.IsExported(name) {
		return name
	}
	return strings.TrimSuffix(unit, testUnit) + " " + name
}

func methodName(key string) string { return key[strings.LastIndexByte(key, ' ')+1:] }

// typeSet adds the method set of the type el to set, following aliases,
// definitions and embedded interfaces. It reports whether el is an interface.
func (g *goSet) typeSet(el store.Element, set *goMethodSet, seen map[string]bool) bool {
	if seen[el.QualifiedName] {
		return true
	}
	seen[el.QualifiedName] = true
	ts, ok := g.spec(el)
	if !ok {
		set.open = append(set.open, "the declaration of "+el.Name+" could not be read")
		return true
	}
	return g.exprSet(ts.Type, el.FilePath, tparamNames(ts.TypeParams), set, seen)
}

func (g *goSet) exprSet(x ast.Expr, file string, tparams map[string]bool, set *goMethodSet, seen map[string]bool) bool {
	notIndexed := func(name string) bool {
		set.open = append(set.open, name+" is not indexed")
		return true
	}
	switch t := x.(type) {
	case *ast.InterfaceType:
		for _, f := range t.Methods.List {
			ft, ok := f.Type.(*ast.FuncType)
			if len(f.Names) == 0 || !ok {
				if !g.exprSet(f.Type, file, tparams, set, seen) {
					set.constraint = true
				}
				continue
			}
			for _, n := range f.Names {
				set.methods[methodKey(g.unit(file), n.Name)] = g.signature(ft, file, tparams)
			}
		}
		return true
	case *ast.ParenExpr:
		return g.exprSet(t.X, file, tparams, set, seen)
	case *ast.UnaryExpr, *ast.BinaryExpr:
		set.constraint = true
		return true
	case *ast.Ident:
		switch {
		case tparams[t.Name]:
			return false
		case t.Name == "error" && types.Universe.Lookup(t.Name) != nil:
			set.methods["Error"] = goSig{text: "()(string,)"}
			return true
		case t.Name == "comparable":
			set.constraint = true
			return true
		case t.Name == "any":
			return true
		case types.Universe.Lookup(t.Name) != nil:
			return false
		}
		if el, ok := g.lookup(g.unitOf(file, t.Name), t.Name); ok {
			return g.typeSet(el, set, seen)
		}
		return notIndexed(t.Name)
	case *ast.SelectorExpr:
		pkg, _ := t.X.(*ast.Ident)
		if pkg == nil {
			return false
		}
		if p, certain := g.followPath(file, pkg.Name); p != "" {
			if dir, in := g.importDir(file, p); in {
				if el, found := g.lookup(g.imported(file, dir, t.Sel.Name), t.Sel.Name); found {
					if !certain {
						set.open = append(set.open, "which package "+pkg.Name+" is, is not known")
					}
					return g.typeSet(el, set, seen)
				}
			}
		}
		return notIndexed(types.ExprString(t))
	case *ast.IndexExpr, *ast.IndexListExpr:
		set.open = append(set.open, "the type arguments of "+types.ExprString(t)+" are not applied")
		return true
	}
	return false
}

func tparamNames(list *ast.FieldList) map[string]bool {
	if list == nil {
		return nil
	}
	out := map[string]bool{}
	for _, f := range list.List {
		for _, n := range f.Names {
			out[n.Name] = true
		}
	}
	return out
}

// methodSig is the signature of the method element m, a declared method or the
// spec of an interface.
func (g *goSet) methodSig(m store.Element, key string) (goSig, bool) {
	if graph.IsInterfaceSpec(m) {
		_, owner, _ := receiverOf(m.QualifiedName)
		el, ok := g.declaredIn(m.FilePath, owner)
		if !ok {
			return goSig{}, false
		}
		set := goMethodSet{methods: map[string]goSig{}}
		g.typeSet(el, &set, map[string]bool{})
		sig, ok := set.methods[key]
		return sig, ok
	}
	f, _ := parser.ParseFile(token.NewFileSet(), "", "package p\n"+g.content(m), parser.SkipObjectResolution)
	if f == nil {
		return goSig{}, false
	}
	// A body clipped at the size cap still parses its header.
	for _, d := range f.Decls {
		if fd, ok := d.(*ast.FuncDecl); ok && fd.Recv != nil && len(fd.Recv.List) == 1 {
			return g.signature(fd.Type, m.FilePath, receiverTypeParams(fd.Recv.List[0].Type)), true
		}
	}
	return goSig{}, false
}

func receiverTypeParams(x ast.Expr) map[string]bool {
	if s, ok := x.(*ast.StarExpr); ok {
		x = s.X
	}
	var args []ast.Expr
	switch t := x.(type) {
	case *ast.IndexExpr:
		args = []ast.Expr{t.Index}
	case *ast.IndexListExpr:
		args = t.Indices
	}
	out := map[string]bool{}
	for _, a := range args {
		if id, ok := a.(*ast.Ident); ok {
			out[id.Name] = true
		}
	}
	return out
}

// isTestdata reports a file the go tool builds no package from.
func isTestdata(file string) bool { return strings.Contains("/"+file, "/testdata/") }

func fieldNames(t *ast.StructType) map[string]bool {
	out := map[string]bool{}
	for _, f := range t.Fields.List {
		for _, n := range f.Names {
			out[n.Name] = true
		}
	}
	return out
}

// embeddedFields is the types a struct embeds, without pointer or arguments.
func embeddedFields(t *ast.StructType) []ast.Expr {
	var out []ast.Expr
	for _, f := range t.Fields.List {
		if len(f.Names) == 0 {
			out = append(out, bareEmbed(f.Type))
		}
	}
	return out
}

func bareEmbed(x ast.Expr) ast.Expr {
	for {
		switch t := x.(type) {
		case *ast.StarExpr:
			x = t.X
		case *ast.ParenExpr:
			x = t.X
		case *ast.IndexExpr:
			x = t.X
		case *ast.IndexListExpr:
			x = t.X
		default:
			return x
		}
	}
}

// embeddedName is the name a type is written with, "" for one that has none.
func embeddedName(x ast.Expr) string {
	if id := embeddedIdent(x); id != nil {
		return id.Name
	}
	return ""
}

func embeddedIdent(x ast.Expr) *ast.Ident {
	switch t := bareEmbed(x).(type) {
	case *ast.Ident:
		return t
	case *ast.SelectorExpr:
		return t.Sel
	}
	return nil
}

// target is the "unit name" the embedded type x of file stands for.
func (g *goSet) target(x ast.Expr, file string) string { return g.aliasTarget(x, file, 0) }

// aliasTarget is target after depth aliases: two builds, or broken source, can
// make aliases name each other.
func (g *goSet) aliasTarget(x ast.Expr, file string, depth int) string {
	unit, name := "", ""
	switch t := bareEmbed(x).(type) {
	case *ast.Ident:
		if t.Name == "error" {
			return builtinError
		}
		unit, name = g.unitOf(file, t.Name), t.Name
	case *ast.SelectorExpr:
		pkg, _ := t.X.(*ast.Ident)
		if pkg == nil {
			return ""
		}
		p, certain := g.followPath(file, pkg.Name)
		if p == "" {
			return ""
		}
		var ok bool
		if unit, ok = g.importDir(file, p); !ok {
			return ""
		}
		name = t.Sel.Name
		unit = g.imported(file, unit, name)
		if !certain {
			g.unread = "an embedded " + name + " could not be resolved"
		}
	}
	el, ok := g.lookup(unit, name)
	if !ok {
		return ""
	}
	// Two builds may declare the name, one as an alias and one not.
	el = g.built(el)
	if ts, ok := g.spec(el); ok && ts.Assign.IsValid() {
		if depth >= maxAliases {
			g.unread = "a chain of aliases is too long to follow"
		} else if t := g.aliasTarget(ts.Type, el.FilePath, depth+1); t != "" {
			return t
		}
	}
	return g.unit(el.FilePath) + " " + name
}

// unknownPackage reports a qualified type whose qualifier no import of file
// names: a package called otherwise than its directory.
func (g *goSet) unknownPackage(x ast.Expr, file string) bool {
	sel, ok := bareEmbed(x).(*ast.SelectorExpr)
	if !ok {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	if ok {
		_, ok = g.importPath(file, pkg.Name)
	}
	return !ok
}

// goType is a declared type as another one names it.
type goType struct {
	el   store.Element
	spec *ast.TypeSpec
}

// namedBy is the types whose declaration names the type of key, a "unit name",
// read from the references the index holds. The index takes a package to be
// called as its folder is: qualifiedOf has those it holds no reference of.
func (g *goSet) namedBy(key string) []goType {
	if out, ok := g.users[key]; ok || g.err != nil {
		return out
	}
	unit, name, _ := strings.Cut(key, " ")
	var out []goType
	if el, ok := g.lookup(unit, name); ok {
		var rels []store.Relationship
		rels, g.err = g.e.st.Incoming(g.ctx, el.QualifiedName)
		for _, r := range rels {
			// A method is no type: its name holds a dot.
			if strings.Contains(symbolOf(r.Source), ".") {
				continue
			}
			if from, ok := g.typeByQN(r.Source); ok && g.stands(from) {
				if ts, ok := g.spec(from); ok {
					out = append(out, goType{el: from, spec: ts})
				}
			}
		}
	}
	slices.SortFunc(out, func(a, b goType) int { return strings.Compare(a.el.QualifiedName, b.el.QualifiedName) })
	out = slices.CompactFunc(out, func(a, b goType) bool { return a.el.QualifiedName == b.el.QualifiedName })
	g.users[key] = out
	return out
}

// packageSelector is a name written after a dot, as that of another package is.
var packageSelector = regexp.MustCompile(`\.\s*([\pL_][\pL\pN_]*)`)

// qualifiedUsers is the Go types that write name after a dot.
func (g *goSet) qualifiedUsers(name string) []store.Element {
	if g.qualified == nil {
		g.qualified = map[string][]store.Element{}
		for _, el := range g.goTypes {
			seen := map[string]bool{}
			for _, m := range packageSelector.FindAllStringSubmatch(el.Content, -1) {
				if !seen[m[1]] {
					seen[m[1]] = true
					g.qualified[m[1]] = append(g.qualified[m[1]], el)
				}
			}
		}
	}
	return g.qualified[name]
}

// qualifiedOf resolves once what the types that write name after a package embed
// or are defined from.
func (g *goSet) qualifiedOf(name string) *embedding {
	if by, ok := g.byQualified[name]; ok {
		return by
	}
	by := &embedding{of: map[string][]goType{}}
	for _, w := range g.qualifiedUsers(name) {
		for _, el := range g.typesIn(w.FilePath, w.Name) {
			ts, ok := g.spec(el)
			if !ok {
				continue
			}
			added := map[string]bool{}
			for _, x := range writtenIn(ts) {
				if !g.mayBeOfTheProject(x, el.FilePath, name) {
					continue
				}
				to := g.target(x, el.FilePath)
				if to == "" {
					by.unknown = by.unknown || g.unknownPackage(x, el.FilePath)
				} else if !added[to] {
					added[to] = true
					by.of[to] = append(by.of[to], goType{el: el, spec: ts})
				}
			}
		}
	}
	g.byQualified[name] = by
	return by
}

// writtenIn is the types that ts embeds, or else the one it is declared as.
func writtenIn(ts *ast.TypeSpec) []ast.Expr {
	switch x := ts.Type.(type) {
	case *ast.StructType:
		return embeddedFields(x)
	case *ast.InterfaceType:
		var out []ast.Expr
		for _, m := range x.Methods.List {
			if len(m.Names) == 0 {
				out = append(out, m.Type)
			}
		}
		return out
	}
	return []ast.Expr{ts.Type}
}

// mayBeOfTheProject reports that x, written in file, names with a package a type
// called name that may be one of the project: one from outside, which may be
// called otherwise than its path ends, says nothing about it.
func (g *goSet) mayBeOfTheProject(x ast.Expr, file, name string) bool {
	sel, ok := bareEmbed(x).(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != name {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	if !ok {
		return false
	}
	if p, _ := g.followPath(file, pkg.Name); p != "" {
		return len(g.importDirs(file, p)) > 0
	}
	// Listed without a path: a package of the project may have it.
	_, doubt := g.importsOf(file)[pkg.Name]
	return doubt
}

// typeByQN is the Go type element called qn.
func (g *goSet) typeByQN(qn string) (store.Element, bool) {
	el, ok := g.byQN[qn]
	if !ok && g.err == nil {
		el, _, g.err = elementByQN(g.ctx, g.reads, qn)
		g.byQN[qn] = el
	}
	return el, el.ElementType == "type" && el.Language == "go"
}

// goEmbedder is a type that embeds another: a struct, or an interface.
type goEmbedder struct {
	key   string // "unit name"
	iface bool
	in    string // the file of the declaration that embeds
}

const builtinError = "builtin error"

// typesIn is the declarations of the type called name that file holds and this
// machine reads.
func (g *goSet) typesIn(file, name string) []store.Element {
	var out []store.Element
	for _, el := range g.inUnit(name, g.unit(file)) {
		if el.ElementType == "type" && el.FilePath == file && g.stands(el) {
			out = append(out, el)
		}
	}
	return out
}

// storedEmbeds is the structs that the stored Go uses say embed a type called
// name, false when they are not all stored.
func (g *goSet) storedEmbeds(name string) ([]goType, []string, bool) {
	if g.stored == nil || g.err != nil {
		return nil, nil, false
	}
	if out, ok := g.embeds[name]; ok {
		return out, g.bareBy[name], true
	}
	var found []store.GoEmbedding
	found, g.err = g.stored.GoEmbeddings(g.ctx, name)
	var out []goType
	var bare []string // those that embed the name without a package
	for _, f := range found {
		for _, el := range g.typesIn(f.File, f.Struct) {
			if f.Qualifier == "" {
				bare = append(bare, g.unit(el.FilePath)+" "+el.Name)
			}
			if ts, ok := g.spec(el); ok {
				out = append(out, goType{el: el, spec: ts})
			}
		}
	}
	g.embeds[name], g.bareBy[name] = out, bare
	return out, bare, true
}

// embedders is the types that embed the type of key, a "unit name": the structs
// and, of an interface, the interfaces and the definitions from it too.
func (g *goSet) embedders(key string, iface bool) []goEmbedder {
	asked := goEmbedder{key: key, iface: iface}
	if out, ok := g.embeddedBy[asked]; ok {
		return out
	}
	_, name, _ := strings.Cut(key, " ")
	_, bare, stored := g.storedEmbeds(name)
	var types []goType
	seen := map[string]bool{}
	var out []goEmbedder
	// The predeclared error has no element to be referred to.
	if key == builtinError {
		if !stored {
			g.unread = "the structs that embed error are not all known"
		}
		for _, k := range slices.Compact(slices.Sorted(slices.Values(bare))) {
			seen[k] = true
			out = append(out, goEmbedder{key: k})
		}
	} else if iface || !stored {
		types = slices.Clone(g.namedBy(key))
	}
	// A type may be embedded under the name of an alias of it.
	names := map[string]bool{name: true}
	for _, a := range g.aliasesOf(key) {
		names[a.Name] = true
		if iface || !stored {
			types = append(types, g.namedBy(g.unit(a.FilePath)+" "+a.Name)...)
		}
	}
	// Nor has an interface that embeds it a reference to be found by.
	if key == builtinError {
		types = append(types, g.mayEmbedError(names)...)
	}
	for _, n := range slices.Sorted(maps.Keys(names)) {
		types = append(types, g.known(g.embeddingOf(n), n, key)...)
		if iface || !stored {
			types = append(types, g.known(g.qualifiedOf(n), n, key)...)
		}
	}
	for _, t := range types {
		var embedded []ast.Expr
		from := goEmbedder{key: g.unit(t.el.FilePath) + " " + t.el.Name}
		switch x := t.spec.Type.(type) {
		case *ast.StructType:
			embedded = embeddedFields(x)
			g.fields[from.key] = fieldNames(x)
		case *ast.InterfaceType:
			from.iface = true
			for _, m := range x.Methods.List {
				if len(m.Names) == 0 {
					embedded = append(embedded, m.Type)
				}
			}
		case *ast.Ident, *ast.SelectorExpr, *ast.IndexExpr, *ast.IndexListExpr, *ast.ParenExpr:
			if from.iface = true; iface && !t.spec.Assign.IsValid() {
				embedded = []ast.Expr{t.spec.Type}
			}
		}
		if !seen[from.key] && slices.ContainsFunc(embedded, func(x ast.Expr) bool {
			to := g.target(x, t.el.FilePath)
			if n := embeddedName(x); to == "" && names[n] && g.unknownPackage(x, t.el.FilePath) {
				g.unread = "an embedded " + n + " could not be resolved"
			}
			return to == key
		}) {
			seen[from.key] = true
			from.in = t.el.FilePath
			out = append(out, from)
		}
	}
	// A type defined from a struct has what it embeds, whatever it declares.
	for i := 0; i < len(out); i++ {
		if out[i].iface {
			continue
		}
		for _, d := range g.definedFrom(out[i].key) {
			if !seen[d] {
				seen[d] = true
				out = append(out, goEmbedder{key: d, in: out[i].in})
			}
		}
	}
	slices.SortFunc(out, func(a, b goEmbedder) int { return strings.Compare(a.key, b.key) })
	g.embeddedBy[asked] = out
	return out
}

// known is the types that by has for key: where the package of one that writes
// name is not known, the answer stays open.
func (g *goSet) known(by *embedding, name, key string) []goType {
	if by.unknown {
		g.unread = "an embedded " + name + " could not be resolved"
	}
	return by.of[key]
}

// mayEmbedError is the types that are no struct and write one of names, those of
// the predeclared error: interfaces that may embed it and definitions from it.
func (g *goSet) mayEmbedError(names map[string]bool) []goType {
	var out []goType
	for _, el := range g.goTypes {
		if !slices.ContainsFunc(slices.Collect(maps.Keys(names)), func(n string) bool { return strings.Contains(el.Content, n) }) {
			continue
		}
		ts := declOf(el.Content, el.Name)
		if ts == nil {
			continue
		}
		// A package may give the name to a type of its own.
		if _, own := g.lookup(g.unit(el.FilePath), "error"); own {
			continue
		}
		if _, is := ts.Type.(*ast.StructType); !is && g.stands(el) {
			out = append(out, goType{el: el, spec: ts})
		}
	}
	return out
}

// embedding is the structs that embed one name, by the key of what they embed.
type embedding struct {
	of      map[string][]goType
	unknown bool // one writes it with a qualifier no import names
}

// embeddingOf resolves once what the structs that embed name write.
func (g *goSet) embeddingOf(name string) *embedding {
	if by, ok := g.byEmbed[name]; ok {
		return by
	}
	by := &embedding{of: map[string][]goType{}}
	structs, _, _ := g.storedEmbeds(name)
	for _, t := range structs {
		st, ok := t.spec.Type.(*ast.StructType)
		if !ok {
			continue
		}
		g.fields[g.unit(t.el.FilePath)+" "+t.el.Name] = fieldNames(st)
		added := map[string]bool{}
		for _, x := range embeddedFields(st) {
			to := g.target(x, t.el.FilePath)
			if to == "" {
				by.unknown = by.unknown || embeddedName(x) == name && g.unknownPackage(x, t.el.FilePath)
			} else if !added[to] {
				added[to] = true
				by.of[to] = append(by.of[to], t)
			}
		}
	}
	g.byEmbed[name] = by
	return by
}

// aliasesFor is the aliases written as name that stand for key.
func (g *goSet) aliasesFor(name, key string) []goType {
	by, ok := g.byTarget[name]
	if !ok {
		by = map[string][]goType{}
		for _, a := range g.aliasedAs[name] {
			to := g.target(a.spec.Type, a.el.FilePath)
			by[to] = append(by[to], a)
		}
		g.byTarget[name] = by
	}
	return by[key]
}

// aliasesOf is the alias declarations that stand for the type of key, a "unit
// name", directly or through other aliases.
func (g *goSet) aliasesOf(key string) []store.Element {
	_, name, _ := strings.Cut(key, " ")
	names, asked := []string{name}, map[string]bool{name: true}
	var out []store.Element
	for i := 0; i < len(names); i++ {
		for _, a := range g.aliasesFor(names[i], key) {
			out = append(out, a.el)
			if !asked[a.el.Name] {
				asked[a.el.Name] = true
				names = append(names, a.el.Name)
			}
		}
	}
	return out
}

// definedFrom is the types defined from the type of key. They have what its
// underlying type gives, so what it embeds, and none of its declared methods.
func (g *goSet) definedFrom(key string) []string {
	_, name, _ := strings.Cut(key, " ")
	users, names := slices.Clone(g.namedBy(key)), map[string]bool{name: true}
	for _, a := range g.aliasesOf(key) {
		names[a.Name] = true
		users = append(users, g.namedBy(g.unit(a.FilePath)+" "+a.Name)...)
	}
	for _, n := range slices.Sorted(maps.Keys(names)) {
		users = append(users, g.known(g.qualifiedOf(n), n, key)...)
	}
	var out []string
	for _, t := range users {
		// A defined pointer type has no method, so the star is not removed.
		switch ast.Unparen(t.spec.Type).(type) {
		case *ast.Ident, *ast.SelectorExpr, *ast.IndexExpr, *ast.IndexListExpr:
			if !t.spec.Assign.IsValid() && g.target(t.spec.Type, t.el.FilePath) == key {
				out = append(out, g.unit(t.el.FilePath)+" "+t.el.Name)
			}
		}
	}
	return out
}

// readTypes reads every Go type once: an alias is embedded under its own name,
// and no reference names a struct that embeds a type from outside the index.
func (g *goSet) readTypes() []store.Element {
	read := g.e.st.GoTypes
	if st, ok := g.e.st.(interface {
		GoTypeSources(context.Context) ([]store.Element, error)
	}); ok {
		read = st.GoTypeSources
	}
	types, err := read(g.ctx)
	if err != nil {
		g.err = err
		return nil
	}
	g.goTypes = types
	for _, el := range types {
		if !strings.Contains(el.Content, "=") {
			continue
		}
		// These elements have no qualified name, which g.spec caches by.
		if ts := declOf(el.Content, el.Name); ts != nil && ts.Assign.IsValid() {
			g.isAlias[el.FilePath+" "+el.Name] = true
			if name := embeddedName(ts.Type); name != "" {
				g.aliasedAs[name] = append(g.aliasedAs[name], goType{el: el, spec: ts})
			}
		}
	}
	return types
}

// taken reports that the selector of key on the struct of k is not the method
// found for it: the shallowest depth that has the name holds a field of it, or
// more than one method.
func (g *goSet) taken(k, key string, holds map[string]*promoted) bool {
	name := methodName(key)
	level, seen := map[string]int{k: 1}, map[string]bool{}
	for len(level) > 0 && g.err == nil {
		methods, field := 0, false
		next := map[string]int{} // how often each type is embedded one deeper
		for t, n := range level {
			if seen[t] {
				continue
			}
			seen[t] = true
			if p := holds[t]; p != nil && (p.depth == 0 || p.iface) {
				methods += n
				continue
			}
			st, file := g.structOf(t)
			if st == nil {
				continue
			}
			named := methodKey(g.unit(file), name) == key
			for _, f := range st.Fields.List {
				for _, id := range f.Names {
					field = field || named && id.Name == name
				}
				if len(f.Names) == 0 {
					field = field || named && embeddedName(f.Type) == name
					if to := g.target(f.Type, file); to != "" {
						next[to] += n
					}
				}
			}
		}
		if field || methods > 0 {
			return field || methods > 1
		}
		level = next
	}
	return false
}

// structOf is the struct the type of key is, or is defined from, and the file
// that writes it.
func (g *goSet) structOf(key string) (*ast.StructType, string) {
	for range maxAliases {
		unit, name, _ := strings.Cut(key, " ")
		el, ok := g.lookup(unit, name)
		if !ok {
			break
		}
		el = g.built(el)
		ts, ok := g.spec(el)
		if !ok {
			break
		}
		switch t := ts.Type.(type) {
		case *ast.StructType:
			return t, el.FilePath
		case *ast.Ident, *ast.SelectorExpr, *ast.IndexExpr, *ast.IndexListExpr, *ast.ParenExpr:
			key = g.target(ts.Type, el.FilePath)
		default:
			return nil, ""
		}
	}
	return nil, ""
}

// promoted is how a type gets a method: declared, or from what it embeds at
// depth.
type promoted struct {
	depth     int
	decls     []store.Element
	iface     bool   // an interface, which is no implementer
	ambiguous bool   // two embedded types give it at one depth
	in        string // the file of the declaration that embeds it
}

// holders is the types whose method set holds the method of key, by "unit name".
func (g *goSet) holders(key string) map[string]*promoted {
	name, pkg := methodName(key), ""
	if i := strings.LastIndexByte(key, ' '); i >= 0 {
		pkg = key[:i]
	}
	out := map[string]*promoted{}
	for _, m := range g.find(name) {
		if m.Name != name || m.Language != "go" || m.ElementType != "method" {
			continue
		}
		_, owner, ok := receiverOf(m.QualifiedName)
		unit := g.unit(m.FilePath)
		if !ok || pkg != "" && strings.TrimSuffix(unit, testUnit) != pkg {
			continue
		}
		k := unit + " " + owner
		// A method declared on an alias is one of the type it names.
		if el, ok := g.lookup(unit, owner); ok {
			if ts, ok := g.spec(el); ok && ts.Assign.IsValid() {
				k = cmp.Or(g.target(ts.Type, el.FilePath), k)
			}
		}
		if out[k] == nil {
			out[k] = &promoted{iface: graph.IsInterfaceSpec(m)}
		}
		out[k].decls = append(out[k].decls, m)
	}
	frontier := slices.Sorted(maps.Keys(out))
	if key == "Error" {
		// Interfaces that embed it, and definitions from it, have the method too.
		out[builtinError] = &promoted{iface: true}
		frontier = append(frontier, builtinError)
	}
	for depth := 1; len(frontier) > 0 && g.err == nil; depth++ {
		var next []string
		for _, k := range frontier {
			from := out[k]
			if from.ambiguous {
				continue
			}
			for _, t := range g.embedders(k, from.iface) {
				have := out[t.key]
				switch {
				case g.fields[t.key][name]: // a field of that name hides it
				case have == nil:
					out[t.key] = &promoted{depth: depth, decls: from.decls, iface: t.iface, in: t.in}
					next = append(next, t.key)
				case have.depth != depth || t.iface:
				case have.in != "" && t.in != "" && have.in != t.in:
					// Another build declares the type over another one.
					have.decls = append(slices.Clip(have.decls), from.decls...)
				default:
					have.ambiguous = true
				}
			}
		}
		frontier = next
	}
	for k, p := range out {
		if p.depth > 0 && !p.iface && !p.ambiguous && g.taken(k, key, out) {
			p.ambiguous = true
		}
	}
	delete(out, builtinError)
	return out
}
