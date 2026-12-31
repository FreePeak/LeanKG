package index

import (
	"github.com/FreePeak/LeanKG/internal/store"
	"go/ast"
	"go/token"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
)

// goSeed is one name a Go element uses, read from the AST rather than from its
// text. Kinds:
//   - "ident": a bare identifier resolved in the same package (a function, type,
//     const or var; never a method, which a bare identifier cannot name);
//   - "qualified": alias.Name where alias is an import name (cross-package;
//     resolved by qualifiedEdges from the file's qualified seeds);
//   - "method": x.Name, called (Call true) or taken as a value (a call argument,
//     an assignment or a composite-literal element). Recv is what the syntax
//     says of x's type; crosspkg.go resolves the name against it.
//
// A selector that is neither called nor a value (a field read) makes no seed.
//
// Call is true for a call site (the CallExpr's function), false for a plain
// reference (a type in a signature, a composite literal's type, a value use).
type goSeed struct {
	Kind  string
	Alias string // qualified only
	Name  string
	Line  int
	Call  bool
	Recv  recvRef // method only
}

// typeRef names a Go type as the source writes it. Path is the import path of
// its package ("" for the declaring file's own package), Name the bare type name.
type typeRef struct {
	Path, Name string
}

// recvRef says what the syntax gives of a receiver's static type. The zero value
// is an unknown receiver. Otherwise exactly one field is set:
//   - Type: the receiver has this type (a parameter, a receiver, a declared
//     variable, a composite literal);
//   - Type and Var: Type is no type but a name the declaration does not bind: the
//     package variable of that name (crosspkg.go varType), or else the type of
//     a method expression T.M;
//   - Type and Field: the receiver is the field Field of a value of Type (r.field);
//   - Ctor and Index: the receiver is result number Index (0 for the first) of
//     a call to the function Ctor: a same-package function, or, when Qual is set,
//     a function of the package with that import path;
//   - Type, Method and Index: result Index of that method of a value of Type.
//
// Field may also follow Ctor: a field of a constructed value.
//
// Then lists the further steps, applied last: " .f" is field f of the value,
// " ()m" the first result of its method m (a chain such as n.X.Type()).
//
// Elem, when set, says the receiver is not that value but an element of it: a
// range or index variable over a container ("[]" for the values of a slice,
// array or map, "chan " for what a channel delivers).
type recvRef struct {
	Elem   string
	Type   typeRef
	Var    bool
	Field  string
	Ctor   string
	Qual   string
	Method string
	Index  int
	Then   string
}

// goDecls are the type declarations of a Go package (or one file of it) that
// receiver typing reads. Per file, they come from goDefinitions; crosspkg.go
// merges the files of a directory.
type goDecls struct {
	structs map[string]goStruct  // struct type name -> its fields and embedded types
	ifaces  map[string]goIface   // interface type name -> its methods and embedded interfaces
	ctors   map[string][]typeRef // function name -> the type of each result (zero when not a type name)
	methods map[string][]string  // type name -> the method names declared on it (all its files)
	vars    map[string][]goVar   // package variable name -> its declarations, one a build
	split   map[string]bool      // functions ("f", "T.m") and fields ("T.f") that files type differently
	builds  map[string]string    // file -> its //go:build expression
	solo    map[string]bool      // files that are programs of their own (programs.go)
	xtest   map[string]bool      // files of an external test package (p_test)
	embeds  []store.GoEmbed      // what each top-level struct embeds, as written
}

// goIface is one interface type as dispatch sees it: the method names it declares
// itself, and the interfaces it embeds (their methods are part of its method set).
type goIface struct {
	methods []string
	embeds  []typeRef
}

// goVar is one declaration of a package variable: the file that writes it, its
// package clause and what that file says of its type. The ref is kept unresolved, so that a lookup
// through it is recorded by the directory that asks (relink.go), and encoded
// (encodeRef), as the run holds every package's variables.
type goVar struct {
	file, pkg, ref string
}

// goStruct is one struct type as receiver typing sees it.
type goStruct struct {
	fields   map[string]typeRef // named fields whose type is a (qualified) type name
	embedded []typeRef          // embedded types, whose methods are promoted
}

func newGoDecls() goDecls {
	return goDecls{structs: map[string]goStruct{}, ifaces: map[string]goIface{}, ctors: map[string][]typeRef{}, methods: map[string][]string{}, vars: map[string][]goVar{}, split: map[string]bool{}, builds: map[string]string{}, solo: map[string]bool{}, xtest: map[string]bool{}}
}

// dropUntyped forgets the variables that no declaration types: a lookup finds
// nothing for them either way. One that only some builds type is kept, so that
// their type is not taken for all.
func (d goDecls) dropUntyped() {
	maps.DeleteFunc(d.vars, func(_ string, vars []goVar) bool {
		return !slices.ContainsFunc(vars, func(v goVar) bool { return v.ref != "" })
	})
}

// declaredIn names the file that the variables of its declarations are written
// in, and its package clause.
func (d goDecls) declaredIn(file, pkg string) {
	for _, vars := range d.vars {
		for i := range vars {
			vars[i].file, vars[i].pkg = file, pkg
		}
	}
}

// merge adds the declarations of another file of the same package. Files of two
// builds may declare a function or a struct field twice: the last one counts,
// and split keeps the ones whose types differ, which a package variable does not
// take (crosspkg.go strict).
func (d *goDecls) merge(o goDecls) {
	for fn, results := range o.ctors {
		if was, seen := d.ctors[fn]; seen && !slices.Equal(was, results) {
			d.split[fn] = true
		}
	}
	for name, s := range o.structs {
		for field, t := range s.fields {
			if was, seen := d.structs[name].fields[field]; seen && was != t {
				d.split[name+"."+field] = true
			}
		}
	}
	maps.Copy(d.structs, o.structs)
	maps.Copy(d.ifaces, o.ifaces)
	maps.Copy(d.ctors, o.ctors)
	for t, names := range o.methods {
		d.methods[t] = append(d.methods[t], names...)
	}
	for name, vars := range o.vars {
		d.vars[name] = append(d.vars[name], vars...)
	}
}

// goDefinitions parses one Go file with the standard-library parser and
// returns its file-scope definitions, the name seeds of each definition (seeds[i]
// belongs to defs[i]), its import names (name -> import path, an unaliased
// import under its default name), its blank and dot imports (bare) and the type
// declarations receiver typing reads. It is CGO-free and used by every build. A
// non-nil err is the parser's rejection of the file; the caller then falls back
// to the regex tier.
//
// Ranges come from AST positions: a declaration starts on its keyword or name
// line and ends on its last token, so a comment or a string that merely looks
// like a declaration is never an element. Methods are owned by their receiver's
// bare type name ("*Set[T]" -> "Set"). Interfaces and structs are one element
// each. An interface's declared method specs are method elements owned by it
// (Spec), and an embedded interface is not an element; struct members are not
// separate elements.
func goDefinitions(src []byte, named func(string) string) (defs []indexDef, seeds [][]goSeed, imports map[string]string, bare bareImports, decls goDecls, pkg string, err error) {
	return goWalk(src, false, named)
}

// goWalk is goDefinitions; declsOnly keeps no seeds, for a caller that reads
// the definitions and declarations alone. The walk is the same one, so the
// inline interfaces it meets reach decls either way.
func goWalk(src []byte, declsOnly bool, named func(string) string) (defs []indexDef, seeds [][]goSeed, imports map[string]string, bare bareImports, decls goDecls, pkg string, err error) {
	fset, f, err := parseGo(src)
	if f == nil {
		return nil, nil, nil, bareImports{}, goDecls{}, "", err
	}
	imports = importPaths(f, named)
	bare = collectBareImports(f)
	w := &seedWalker{fset: fset, imports: imports, lits: map[string]goIface{}, declsOnly: declsOnly}
	decls = newGoDecls()
	// Unadjusted: a //line directive must not move an element off its source.
	line := func(p token.Pos) int { return fset.PositionFor(p, false).Line }
	add := func(kind, name string, start, end token.Pos, owner string, refs []goSeed) {
		if name == "_" {
			bare.uses = append(bare.uses, refs...)
			return
		}
		defs = append(defs, indexDef{Kind: kind, Name: name, StartLine: line(start), EndLine: line(end), Owner: owner})
		seeds = append(seeds, refs)
	}
	for _, decl := range f.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			kind, owner := "function", ""
			if d.Recv != nil && len(d.Recv.List) > 0 {
				kind, owner = "method", bareTypeName(d.Recv.List[0].Type)
				decls.methods[owner] = append(decls.methods[owner], d.Name.Name)
				w.tparams = tparamsOf(d)
				// Keyed "Type.Method"; a function name holds no dot.
				decls.ctors[owner+"."+d.Name.Name] = w.resultTypes(d.Type)
			} else {
				w.tparams = tparamsOf(d)
				decls.ctors[d.Name.Name] = w.resultTypes(d.Type)
			}
			add(kind, d.Name.Name, d.Pos(), d.End(), owner, w.seeds(d))
		case *ast.GenDecl:
			switch d.Tok {
			case token.TYPE:
				for _, s := range d.Specs {
					ts := s.(*ast.TypeSpec)
					add("type", ts.Name.Name, ts.Pos(), ts.End(), "", w.seeds(ts))
					if it, ok := ts.Type.(*ast.InterfaceType); ok && it.Methods != nil {
						// Each declared method spec is a method owned by its interface.
						// An embedded interface (a field with no name) is not one. The
						// spec has no seeds of its own: the names in its signature are
						// the interface's references, already held by its type element,
						// and an empty seed list still keeps the spec off the word heuristic.
						for _, field := range it.Methods.List {
							for _, n := range field.Names {
								defs = append(defs, indexDef{Kind: "method", Name: n.Name, StartLine: line(field.Pos()), EndLine: line(field.End()), Owner: ts.Name.Name, Spec: true})
								seeds = append(seeds, nil)
							}
						}
					}
					w.tparams = tparamsOf(ts)
					w.typeDecl(&decls, ts)
					if st, ok := ts.Type.(*ast.StructType); ok && ts.Name.Name != "_" {
						for _, e := range structEmbeds(st) {
							decls.embeds = append(decls.embeds, store.GoEmbed{Struct: ts.Name.Name, Embedded: e})
						}
					}
				}
			case token.CONST, token.VAR:
				kind := "variable"
				if d.Tok == token.CONST {
					kind = "constant"
				}
				for _, s := range d.Specs {
					vs := s.(*ast.ValueSpec)
					refs := w.seeds(vs)
					for i, name := range vs.Names {
						add(kind, name.Name, vs.Pos(), vs.End(), "", refs)
						if d.Tok == token.VAR && name.Name != "_" {
							decls.vars[name.Name] = append(decls.vars[name.Name], goVar{ref: encodeRef(w.specRef(vs, i))})
						}
					}
				}
			}
		}
	}
	maps.Copy(decls.ifaces, w.lits)
	bare.dynamic = w.dynamic
	return defs, seeds, imports, bare, decls, f.Name.Name, err
}

// ifaceLiteralPrefix starts the synthetic name of an inline interface literal.
const ifaceLiteralPrefix = "interface{"

// isIfaceLiteral reports whether a type name is the synthetic name of an inline
// interface literal (see literalName), not a name the source declares.
func isIfaceLiteral(name string) bool { return strings.HasPrefix(name, ifaceLiteralPrefix) }

// literalName is the synthetic name of an inline interface literal: its method
// set, sorted, with its embedded interfaces ("Path.Name", or "Name" in the
// package). Two literals with the same method set share a name, which is right
// because dispatch depends on the method set alone. The name holds no tab or
// newline, so it can be a KV record field.
func literalName(iface goIface) string {
	parts := slices.Clone(iface.methods)
	for _, e := range iface.embeds {
		if e.Path == "" {
			parts = append(parts, e.Name)
		} else {
			parts = append(parts, e.Path+"."+e.Name)
		}
	}
	slices.Sort(parts)
	return ifaceLiteralPrefix + strings.Join(parts, ";") + "}"
}

// ifaceOf reads an interface type's own methods and embedded interfaces.
func (w *seedWalker) ifaceOf(it *ast.InterfaceType) goIface {
	iface := goIface{methods: interfaceMethodNames(it)}
	for _, f := range it.Methods.List {
		if et, typed := w.typeOf(f.Type); typed && len(f.Names) == 0 {
			iface.embeds = append(iface.embeds, et)
		}
	}
	return iface
}

// typeDecl records what receiver typing reads from one type declaration. w.tparams
// must hold the declaration's type parameters.
func (w *seedWalker) typeDecl(decls *goDecls, ts *ast.TypeSpec) {
	switch t := ts.Type.(type) {
	case *ast.InterfaceType:
		decls.ifaces[ts.Name.Name] = w.ifaceOf(t)
		// A call through the interface has the results its spec states.
		for _, f := range t.Methods.List {
			if ft, ok := f.Type.(*ast.FuncType); ok {
				for _, n := range f.Names {
					decls.ctors[ts.Name.Name+"."+n.Name] = w.resultTypes(ft)
				}
			}
		}
	case *ast.StructType:
		s := goStruct{fields: map[string]typeRef{}}
		for _, f := range t.Fields.List {
			ft, typed := w.typeOf(f.Type)
			if !typed {
				continue
			}
			if len(f.Names) == 0 {
				s.embedded = append(s.embedded, ft)
				s.fields[ft.Name] = ft // an embedded field is named after its type
			}
			for _, n := range f.Names {
				s.fields[n.Name] = ft
			}
		}
		decls.structs[ts.Name.Name] = s
	case *ast.ArrayType, *ast.MapType, *ast.ChanType:
		// A named container keeps its element where a struct keeps a field.
		if c, ok := w.typeOf(ts.Type); ok {
			kind := sliceOf
			if strings.HasPrefix(c.Name, chanOf) {
				kind = chanOf
			}
			c.Name = strings.TrimPrefix(c.Name, kind)
			decls.structs[ts.Name.Name] = goStruct{fields: map[string]typeRef{kind: c}}
		}
	}
}

// interfaceMethodNames returns the method names an interface type declares.
// Embedded interfaces and type-set terms are not methods and are skipped (see
// goIface for the embedded ones).
func interfaceMethodNames(it *ast.InterfaceType) []string {
	if it.Methods == nil {
		return nil
	}
	var out []string
	for _, f := range it.Methods.List {
		for _, n := range f.Names {
			out = append(out, n.Name)
		}
	}
	return out
}

// qualifiedOf collects the qualified seeds of already-qualified elements (their
// qualified names are set), the per-file result the cross-package resolver reads.
func qualifiedOf(els []indexedElem) []qualifiedSeed {
	var out []qualifiedSeed
	for _, e := range els {
		for _, s := range e.seeds {
			if s.Kind == "qualified" {
				out = append(out, qualifiedSeed{Source: e.qn, Alias: s.Alias, Name: s.Name, Line: s.Line, Call: s.Call})
			}
		}
	}
	return out
}

// addDotNames lets each exported bare name of fe also name the member of a dot
// import: the compiler rejects a name that both the package and a dot import
// declare, so only one of the two lookups can find it.
func (fe *fileElements) addDotNames(paths []string) {
	for _, path := range paths {
		alias := "." + path // no identifier starts with a dot
		fe.imports[alias] = path
		for i := range fe.elements {
			e := &fe.elements[i]
			for _, s := range e.seeds {
				if s.Kind == "ident" && token.IsExported(s.Name) {
					s.Kind, s.Alias = "qualified", alias
					e.seeds = append(e.seeds, s)
					fe.qualified = append(fe.qualified, qualifiedSeed{Source: e.qn, Alias: alias, Name: s.Name, Line: s.Line, Call: s.Call})
				}
			}
		}
	}
}

// importPaths maps each import name of a file to its import path: the explicit
// alias; else the package name that named says, which wins over a guess; else
// the default package name, which is the last path element (a trailing
// major-version element "v2" is skipped). Dot and blank imports are not names.
// The default name is a guess: a package outside the run whose name differs from
// its path element is not recognised, and its selectors become method seeds (a
// documented ceiling; no type information is read).
func importPaths(f *ast.File, named func(string) string) map[string]string {
	paths, known, written := map[string]string{}, map[string]string{}, map[string]string{}
	for _, s := range f.Imports {
		path, err := strconv.Unquote(s.Path.Value)
		if err != nil {
			continue
		}
		if s.Name != nil {
			if name := s.Name.Name; name != "_" && name != "." {
				written[name] = path
			}
			continue
		}
		if named != nil {
			if name := named(path); name != "" {
				known[name] = path
				continue
			}
		}
		if name := DefaultPackageName(path); name != "" {
			paths[name] = path
		}
	}
	maps.Copy(paths, known)
	maps.Copy(paths, written)
	return paths
}

// bareImports are the blank and dot imports of a file. They have no name that
// importPaths can key by, so they are kept apart.
type bareImports struct {
	blank []string // import _ "p": the package's init runs for its side effects
	dot   []string // import . "p": its exported names are in scope unqualified
	uses  []goSeed // the uses in blank declarations, which no element owns
	// dynamic is the calls through values, which no seed can name.
	dynamic []goSeed
}

// collectBareImports returns the blank and dot imports of f, by import path.
func collectBareImports(f *ast.File) bareImports {
	var out bareImports
	for _, s := range f.Imports {
		path, err := strconv.Unquote(s.Path.Value)
		if err != nil || s.Name == nil {
			continue
		}
		switch s.Name.Name {
		case "_":
			out.blank = append(out.blank, path)
		case ".":
			out.dot = append(out.dot, path)
		}
	}
	return out
}

// DefaultPackageName guesses the package name of an import path.
func DefaultPackageName(path string) string {
	elems := strings.Split(path, "/")
	name := elems[len(elems)-1]
	if isMajorVersion(name) && len(elems) > 1 {
		name = elems[len(elems)-2]
	}
	return name
}

// isMajorVersion reports whether a path element is a module major version (v2).
func isMajorVersion(s string) bool {
	if len(s) < 2 || s[0] != 'v' {
		return false
	}
	for _, c := range s[1:] {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// seedWalker collects the name seeds of one declaration. Scope is a
// conservative name check, not a resolver: every name declared anywhere in the
// declaration (parameters, results, receiver, type parameters, := and var
// declarations, range and type-switch binds, including those of nested closures)
// is local, so no use of that name is a package-level seed. A local also carries
// the receiver type its bindings give it (scope), and a name bound twice to
// different types is untyped. The known limits: scope is per declaration, not
// per block. A name bound in any block hides a package-level name or import alias
// of the same name for the whole declaration, so a use before that binding and a
// use after the block that holds it are both missed (pinned by
// TestGoBlockLocalNameHidesAliasForWholeDeclaration).
// Dot imports are not tracked, so their members surface as unresolved bare
// identifiers. A blank declaration (`var _ = f()`, `func _()`) makes no element,
// so the uses in it are not recorded: the package element cannot own them
// cleanly (a documented ceiling).
type seedWalker struct {
	fset    *token.FileSet
	imports map[string]string         // import name -> import path
	env     map[string]recvRef        // names the declaration declares -> their receiver type (zero when unknown)
	spans   map[string][][2]token.Pos // where each of those names is in scope
	defs    map[token.Pos]bool        // the identifiers that declare them
	tparams map[string]bool           // type parameter names, which shadow package types
	lits    map[string]goIface        // inline interface literals read so far, by literalName
	out     []goSeed
	// declsOnly drops the seeds (goWalk).
	declsOnly bool
	dynamic   []goSeed // calls through values, over every declaration
}

// seeds returns the seeds of one declaration root (a FuncDecl, TypeSpec or
// ValueSpec), in source order. The declaration's own name is never a seed.
func (w *seedWalker) seeds(root ast.Node) []goSeed {
	w.tparams = tparamsOf(root)
	w.env, w.spans, w.defs = map[string]recvRef{}, map[string][][2]token.Pos{}, map[token.Pos]bool{}
	w.scope(root)
	w.out = nil
	w.walk(root)
	slices.SortStableFunc(w.out, func(a, b goSeed) int { return a.Line - b.Line })
	return w.out
}

// scope binds every name the declaration declares inside itself: parameters,
// results and the receiver (typed by their declared type), := and var declarations
// (typed when recvOf can tell), and range, type-switch, select and local type
// binds (untyped). A name bound twice to different receivers becomes untyped.
func (w *seedWalker) scope(root ast.Node) {
	// ends is where the scope of each enclosing node ends, innermost last.
	ends, nodes := []token.Pos{root.End()}, []bool(nil)
	bind := func(name string, at token.Pos, r recvRef) {
		if name == "_" {
			return
		}
		w.spans[name] = append(w.spans[name], [2]token.Pos{at, ends[len(ends)-1]})
		if old, seen := w.env[name]; seen && old != r {
			r = recvRef{}
		}
		w.env[name] = r
	}
	bindFields := func(fl *ast.FieldList) {
		if fl == nil {
			return
		}
		for _, f := range fl.List {
			var r recvRef
			if t, ok := w.typeOf(f.Type); ok {
				r = recvRef{Type: t}
			}
			for _, n := range f.Names {
				bind(n.Name, f.Pos(), r)
			}
		}
	}
	bindExpr := func(e ast.Expr, at token.Pos, r recvRef) {
		if id, ok := e.(*ast.Ident); ok {
			w.defs[id.Pos()] = true
			bind(id.Name, at, r)
		}
	}
	ast.Inspect(root, func(n ast.Node) bool {
		if n == nil {
			if nodes[len(nodes)-1] {
				ends = ends[:len(ends)-1]
			}
			nodes = nodes[:len(nodes)-1]
			return true
		}
		scoped := false
		switch n.(type) {
		case *ast.BlockStmt, *ast.CaseClause, *ast.CommClause, *ast.IfStmt, *ast.ForStmt,
			*ast.SwitchStmt, *ast.TypeSwitchStmt, *ast.RangeStmt, *ast.FuncLit:
			scoped = true
			ends = append(ends, n.End())
		}
		nodes = append(nodes, scoped)
		switch x := n.(type) {
		case *ast.FuncDecl:
			bindFields(x.Recv)
		case *ast.FuncType:
			bindFields(x.TypeParams)
			bindFields(x.Params)
			bindFields(x.Results)
		case *ast.TypeSpec:
			bindFields(x.TypeParams)
		case *ast.AssignStmt:
			if x.Tok != token.DEFINE {
				break
			}
			for i, l := range x.Lhs {
				id, ok := l.(*ast.Ident)
				if !ok {
					continue
				}
				var r recvRef
				switch {
				case len(x.Lhs) == len(x.Rhs):
					r = w.recvOf(x.Rhs[i])
				case len(x.Rhs) == 1:
					r = w.callRef(x.Rhs[0], i)
				}
				w.defs[id.Pos()] = true
				bind(id.Name, x.End(), r)
			}
		case *ast.RangeStmt:
			if x.Tok == token.DEFINE {
				src := w.recvOf(x.X)
				bindExpr(x.Key, x.Body.Pos(), elemOf(src, chanOf)) // a slice index or map key resolves to nothing
				bindExpr(x.Value, x.Body.Pos(), elemOf(src, sliceOf))
			}
		case *ast.DeclStmt:
			gd, ok := x.Decl.(*ast.GenDecl)
			if !ok {
				break
			}
			for _, s := range gd.Specs {
				switch sp := s.(type) {
				case *ast.ValueSpec:
					for i, id := range sp.Names {
						r := w.specRef(sp, i)
						w.defs[id.Pos()] = true
						bind(id.Name, sp.End(), r)
					}
				case *ast.TypeSpec:
					bind(sp.Name.Name, sp.Name.Pos(), recvRef{})
				}
			}
		}
		return true
	})
}

// specRef is the type a var declaration gives its name number i: the declared
// type, or that of its value.
func (w *seedWalker) specRef(vs *ast.ValueSpec, i int) recvRef {
	switch {
	case vs.Type != nil:
		if t, ok := w.typeOf(vs.Type); ok {
			return recvRef{Type: t}
		}
	case len(vs.Values) == len(vs.Names):
		return w.recvOf(vs.Values[i])
	case len(vs.Values) == 1:
		return w.callRef(vs.Values[0], i)
	}
	return recvRef{}
}

// recvOf reads what the syntax gives of an expression's static type: a name the
// declaration binds, a name of the package or of an imported one, a composite
// literal, a field of any of these, or the result of a call to a function the
// declaration does not bind. Anything else is unknown.
func (w *seedWalker) recvOf(e ast.Expr) recvRef {
	switch x := e.(type) {
	case *ast.ParenExpr:
		return w.recvOf(x.X)
	case *ast.StarExpr:
		return w.recvOf(x.X)
	case *ast.UnaryExpr:
		if x.Op == token.AND {
			return w.recvOf(x.X)
		}
	case *ast.CompositeLit:
		if t, ok := w.typeOf(x.Type); ok {
			return recvRef{Type: t}
		}
	case *ast.Ident:
		if w.local(x.Name, x.Pos()) {
			return w.env[x.Name]
		}
		if _, imported := w.imports[x.Name]; !imported {
			return recvRef{Var: true, Type: typeRef{Name: x.Name}}
		}
	case *ast.SelectorExpr:
		if alias, ok := w.qualifiedAlias(x); ok {
			return recvRef{Var: true, Type: typeRef{Path: w.imports[alias], Name: x.Sel.Name}}
		}
		r := w.recvOf(x.X)
		switch {
		case r == (recvRef{}):
		case r.Field == "" && r.Elem == "" && r.Method == "" && r.Then == "":
			r.Field = x.Sel.Name
			return r
		default:
			r.Then += " ." + x.Sel.Name
			return r
		}
	case *ast.CallExpr, *ast.TypeAssertExpr:
		return w.callRef(e, 0)
	case *ast.IndexExpr:
		return elemOf(w.recvOf(x.X), sliceOf)
	}
	return recvRef{}
}

// callRef reads the type of result index of a call, or of a type assertion (its
// only value is index 0). A call is a function the declaration does not bind: a
// same-package function (resolved later from the package's results) or a function
// of an imported package (a value of a type that package declares, which is
// external unless the package is in the run). A type assertion x.(T) has type T.
func (w *seedWalker) callRef(e ast.Expr, index int) recvRef {
	switch x := e.(type) {
	case *ast.TypeAssertExpr:
		if index == 0 && x.Type != nil {
			if t, ok := w.typeOf(x.Type); ok {
				return recvRef{Type: t}
			}
		}
	case *ast.CallExpr:
		switch fn := instantiated(x.Fun).(type) {
		case *ast.Ident:
			if w.local(fn.Name, fn.Pos()) {
				break
			}
			// make(T) is a T and new(T) a *T, with the methods of T.
			if (fn.Name == "make" || fn.Name == "new") && len(x.Args) > 0 {
				if t, ok := w.typeOf(x.Args[0]); ok {
					return recvRef{Type: t}
				}
				break
			}
			return recvRef{Ctor: fn.Name, Index: index}
		case *ast.SelectorExpr:
			if alias, ok := w.qualifiedAlias(fn); ok {
				return recvRef{Ctor: fn.Sel.Name, Qual: w.imports[alias], Index: index}
			}
			// A method of a value the syntax can type.
			r := w.recvOf(fn.X)
			switch {
			case r == (recvRef{}):
			case r.Type.Name != "" && r.Field == "" && r.Method == "" && r.Elem == "" && r.Then == "":
				r.Method, r.Index = fn.Sel.Name, index
				return r
			case index == 0:
				r.Then += " ()" + fn.Sel.Name
				return r
			}
		}
	}
	return recvRef{}
}

// instantiated unwraps an explicit instantiation (Map[int], Pair[int, string])
// to the generic function it names; any other expression is returned as is.
func instantiated(e ast.Expr) ast.Expr {
	switch x := e.(type) {
	case *ast.IndexExpr:
		return x.X
	case *ast.IndexListExpr:
		return x.X
	}
	return e
}

// resultTypes returns the type of each result of a function, in order. A result
// whose type is not a type name (or a type parameter) is the zero typeRef.
func (w *seedWalker) resultTypes(ft *ast.FuncType) []typeRef {
	if ft.Results == nil {
		return nil
	}
	var out []typeRef
	for _, f := range ft.Results.List {
		t, ok := w.typeOf(f.Type)
		if !ok {
			t = typeRef{}
		}
		for range max(1, len(f.Names)) {
			out = append(out, t)
		}
	}
	return out
}

// typeOf reads a type expression: a type name, a qualified type name whose
// qualifier is an import of the file, an inline interface literal, or any of
// these behind pointers, parentheses and type arguments. A type parameter is not
// a type name.
func (w *seedWalker) typeOf(e ast.Expr) (typeRef, bool) {
	switch x := e.(type) {
	case *ast.InterfaceType:
		iface := w.ifaceOf(x)
		name := literalName(iface)
		w.lits[name] = iface
		return typeRef{Name: name}, true
	case *ast.StarExpr:
		return w.typeOf(x.X)
	case *ast.ParenExpr:
		return w.typeOf(x.X)
	case *ast.IndexExpr:
		return w.typeOf(x.X)
	case *ast.IndexListExpr:
		return w.typeOf(x.X)
	// A container is named by its element: "[]T" (slice, array, variadic or
	// map values) and "chan T". No type has such a name, so no method resolves
	// on the container itself.
	case *ast.ArrayType:
		return w.container(sliceOf, x.Elt)
	case *ast.Ellipsis:
		return w.container(sliceOf, x.Elt)
	case *ast.MapType:
		return w.container(sliceOf, x.Value)
	case *ast.ChanType:
		return w.container(chanOf, x.Value)
	case *ast.Ident:
		return typeRef{Name: x.Name}, !w.tparams[x.Name]
	case *ast.SelectorExpr:
		if base, ok := x.X.(*ast.Ident); ok {
			if path, imported := w.imports[base.Name]; imported {
				return typeRef{Path: path, Name: x.Sel.Name}, true
			}
		}
	}
	return typeRef{}, false
}

const (
	sliceOf = "[]"
	chanOf  = "chan "
)

// container is the typeRef of a container of elem, when elem is a type name.
func (w *seedWalker) container(kind string, elem ast.Expr) (typeRef, bool) {
	t, ok := w.typeOf(elem)
	if !ok {
		return typeRef{}, false
	}
	t.Name = kind + t.Name
	return t, true
}

// elemOf is the receiver an element of r has. An element of an element is not
// followed.
func elemOf(r recvRef, kind string) recvRef {
	if r == (recvRef{}) || r.Elem != "" || r.Then != "" {
		return recvRef{}
	}
	if r.Field == "" && r.Method == "" && r.Ctor == "" {
		if name, ok := strings.CutPrefix(r.Type.Name, kind); ok {
			return recvRef{Type: typeRef{Path: r.Type.Path, Name: name}}
		}
	}
	r.Elem = kind
	return r
}

// walk visits n; a nil or typed-nil node is skipped.
func (w *seedWalker) walk(n ast.Node) {
	if n == nil {
		return
	}
	if v := reflect.ValueOf(n); v.Kind() == reflect.Pointer && v.IsNil() {
		return
	}
	ast.Inspect(n, w.visit)
}

// visit handles the node kinds whose children are not all uses, or whose uses
// depend on position; the rest are walked by ast.Inspect.
func (w *seedWalker) visit(n ast.Node) bool {
	switch x := n.(type) {
	case *ast.FuncDecl:
		// The name is the element's own declaration, not a use.
		w.walk(x.Recv)
		w.walk(x.Type)
		w.walk(x.Body)
		return false
	case *ast.TypeSpec:
		w.walk(x.TypeParams)
		w.walk(x.Type)
		return false
	case *ast.ValueSpec:
		w.walk(x.Type)
		for _, v := range x.Values {
			w.value(v)
		}
		return false
	case *ast.Field:
		// Field and parameter names are declarations; the type is a use.
		w.walk(x.Type)
		return false
	case *ast.KeyValueExpr:
		// A bare key in a composite literal names a struct field, not a use.
		if _, bare := x.Key.(*ast.Ident); !bare {
			w.walk(x.Key)
		}
		w.value(x.Value)
		return false
	case *ast.CompositeLit:
		w.walk(x.Type)
		for _, e := range x.Elts {
			w.value(e)
		}
		return false
	case *ast.AssignStmt:
		for _, l := range x.Lhs {
			w.walk(l)
		}
		for _, r := range x.Rhs {
			if x.Tok == token.ASSIGN || x.Tok == token.DEFINE {
				w.value(r)
			} else {
				w.walk(r) // an operator assignment reads its operand
			}
		}
		return false
	case *ast.LabeledStmt:
		w.walk(x.Stmt)
		return false
	case *ast.BranchStmt:
		return false // a goto/break/continue label is not a use
	case *ast.CallExpr:
		w.callee(x.Fun)
		for _, a := range x.Args {
			w.value(a)
		}
		return false
	case *ast.SendStmt:
		w.walk(x.Chan)
		w.value(x.Value) // `ch <- s.Close` hands the method out
		return false
	case *ast.RangeStmt:
		w.walk(x.Key)
		w.walk(x.Value)
		w.value(x.X) // `for v := range s.All` takes the iterator method
		w.walk(x.Body)
		return false
	case *ast.ReturnStmt:
		// A returned result is a value: `return s.Close` hands the method out.
		for _, r := range x.Results {
			w.value(r)
		}
		return false
	case *ast.SelectorExpr:
		w.selector(x, false, false)
		return false
	case *ast.Ident:
		w.ident(x, false)
		return false
	}
	return true
}

// callee records the use of a called expression.
func (w *seedWalker) callee(e ast.Expr) {
	switch f := e.(type) {
	case *ast.ParenExpr:
		w.callee(f.X)
	case *ast.Ident:
		w.ident(f, true)
	case *ast.SelectorExpr:
		w.selector(f, true, false)
	case *ast.IndexExpr: // Map[int](2): an explicit instantiation calls Map
		w.callee(f.X)
		w.walk(f.Index)
	case *ast.IndexListExpr:
		w.callee(f.X)
		for _, ix := range f.Indices {
			w.walk(ix)
		}
	case *ast.FuncLit, *ast.ArrayType, *ast.MapType, *ast.ChanType, *ast.FuncType,
		*ast.InterfaceType, *ast.StructType, *ast.StarExpr:
		w.walk(e) // a literal called in place, or a conversion
	default:
		w.dynamicCall(e.Pos())
		w.walk(e)
	}
}

func (w *seedWalker) dynamicCall(p token.Pos) {
	w.dynamic = append(w.dynamic, goSeed{Kind: dynamicSeed, Line: w.line(p), Call: true})
}

// value walks an expression passed or stored as a value: a call argument, an
// assignment's right side or a composite-literal element. A selector there may
// be a method value, so it is a seed; a field value is resolved away later.
func (w *seedWalker) value(e ast.Expr) {
	p := e
	for {
		paren, ok := p.(*ast.ParenExpr)
		if !ok {
			break
		}
		p = paren.X
	}
	if sel, ok := p.(*ast.SelectorExpr); ok {
		w.selector(sel, false, true)
		return
	}
	w.walk(e)
}

// selector records the seeds of a selector used as a call (call), as a value
// (value), or as neither. A qualified name is a seed whatever its use. A method
// is a seed only when called or taken as a value, and a plain selector is a
// field read, which makes no seed. The receiver is walked either way.
func (w *seedWalker) selector(sel *ast.SelectorExpr, call, value bool) {
	if alias, ok := w.qualifiedAlias(sel); ok {
		w.add(goSeed{Kind: "qualified", Alias: alias, Name: sel.Sel.Name, Line: w.line(sel.Sel.Pos()), Call: call})
		return
	}
	if call || value {
		w.add(goSeed{Kind: "method", Name: sel.Sel.Name, Line: w.line(sel.Sel.Pos()), Call: call, Recv: w.recvOf(sel.X)})
	}
	w.walk(sel.X)
}

// qualifiedAlias reports whether sel is alias.Name for an import alias the
// declaration does not bind to a local of its own.
func (w *seedWalker) qualifiedAlias(sel *ast.SelectorExpr) (string, bool) {
	id, ok := sel.X.(*ast.Ident)
	if !ok {
		return "", false
	}
	if _, imported := w.imports[id.Name]; !imported {
		return "", false
	}
	if w.local(id.Name, id.Pos()) {
		return "", false
	}
	return id.Name, true
}

// local reports whether name, used at pos, is one the declaration declares:
// outside its scope the name still means what it means outside.
func (w *seedWalker) local(name string, pos token.Pos) bool {
	spans, declared := w.spans[name]
	return declared && (w.defs[pos] || slices.ContainsFunc(spans, func(s [2]token.Pos) bool { return s[0] <= pos && pos < s[1] }))
}

// ident records a bare identifier use unless the declaration declares it.
func (w *seedWalker) ident(id *ast.Ident, call bool) {
	if declared := w.local(id.Name, id.Pos()); id.Name == "_" || declared {
		if call && declared && !w.tparams[id.Name] {
			w.dynamicCall(id.Pos())
		}
		return
	}
	w.add(goSeed{Kind: "ident", Name: id.Name, Line: w.line(id.Pos()), Call: call})
}

func (w *seedWalker) add(s goSeed) {
	if !w.declsOnly {
		w.out = append(w.out, s)
	}
}

func (w *seedWalker) line(p token.Pos) int { return w.fset.PositionFor(p, false).Line }

// tparamsOf returns the type parameter names a declaration declares: those of
// its function types and type specs, and the receiver's type arguments.
func tparamsOf(root ast.Node) map[string]bool {
	out := map[string]bool{}
	add := func(fl *ast.FieldList) {
		if fl == nil {
			return
		}
		for _, f := range fl.List {
			for _, n := range f.Names {
				out[n.Name] = true
			}
		}
	}
	ast.Inspect(root, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.FuncDecl:
			if x.Recv != nil && len(x.Recv.List) > 0 {
				addTypeArgs(out, x.Recv.List[0].Type)
			}
		case *ast.FuncType:
			add(x.TypeParams)
		case *ast.TypeSpec:
			add(x.TypeParams)
		}
		return true
	})
	return out
}

// addTypeArgs adds the names of a receiver's type arguments ("*Set[T]" -> T).
func addTypeArgs(out map[string]bool, e ast.Expr) {
	switch t := e.(type) {
	case *ast.StarExpr:
		addTypeArgs(out, t.X)
	case *ast.ParenExpr:
		addTypeArgs(out, t.X)
	case *ast.IndexExpr:
		if id, ok := t.Index.(*ast.Ident); ok {
			out[id.Name] = true
		}
	case *ast.IndexListExpr:
		for _, ix := range t.Indices {
			if id, ok := ix.(*ast.Ident); ok {
				out[id.Name] = true
			}
		}
	}
}

// bareTypeName returns the bare type name of a type expression: pointers,
// parentheses, type-parameter lists and package qualifiers are stripped
// ("*Set[T]" -> "Set", "*sync.Mutex" -> "Mutex").
func bareTypeName(e ast.Expr) string {
	switch t := e.(type) {
	case *ast.StarExpr:
		return bareTypeName(t.X)
	case *ast.ParenExpr:
		return bareTypeName(t.X)
	case *ast.IndexExpr:
		return bareTypeName(t.X)
	case *ast.IndexListExpr:
		return bareTypeName(t.X)
	case *ast.SelectorExpr:
		return t.Sel.Name
	case *ast.Ident:
		return t.Name
	}
	return ""
}
