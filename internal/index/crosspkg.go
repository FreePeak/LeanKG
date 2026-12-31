package index

import (
	"cmp"
	"context"
	"go/token"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/FreePeak/LeanKG/internal/gitobj"
	"github.com/FreePeak/LeanKG/internal/store"
)

// Cross-package resolution of Go name seeds (goast.go). A method seed x.Name is
// resolved by the static type of x, which the AST tier reads from the syntax
// (goast.go recvOf and callRef); the type decides the target:
//   - qualified `alias.Name`: the import is mapped to a directory of the run by
//     the module table of the go.mod files that cover the run (gomod.go), or by
//     longest suffix match of its path when no go.mod covers the run, then Name is looked
//     up among that directory's exported non-method elements, confidence 0.8;
//   - typed receiver of a module type T: the method T.Name, at 0.4 (method-by-name).
//     When T has no such method but is an interface of the module that declares
//     Name, the interface's own spec of Name (the method element it declares or
//     embeds, at 0.3, "interface-spec") and the module's methods named Name are
//     its implementers (at 0.3, "interface-dispatch"). An implementer must have every method of the
//     interface (its own and its embedded ones, as far as the run knows them).
//     A stdlib or external type links to nothing;
//   - unknown receiver: no edge. The unique-name rule (one module method of the
//     name) was measured at 0.80 to 0.90 on seeded hand checks, below the 0.85
//     target, and was dropped.
//
// A receiver's type comes from its declaration or binding (a parameter, a
// receiver, a var, a composite literal, a type assertion), a package variable of
// its own or of an imported package, a struct field, or the result of a call: a same-package function, or a function of an
// imported package in the run (read from its declarations, or from the KV record
// of an unchanged package). A result of a function of a package outside the run
// is an external type and links to nothing.
//
// Interface-dispatch implementers: at most maxDispatchCandidates of them, test
// files only from test files, and a full method set (the types of the run carry
// their method names, so a partial test double is not an implementer). A
// stdlib-common method name dispatches only through an interface of the caller's
// own package.
//
// Element and declaration data: directories re-extracted this run are read from a
// pre-pass over their Go files (crossIndex.byName and crossIndex.decls), so a
// target declared later in the run is already known. Directories this run does
// not touch are read from the store (Store.FindExact, filtered to the directories
// not re-extracted); their declarations (interfaces, method sets, constructor
// results) come from the KV record their last extraction wrote. Struct fields
// are read only for the caller's own package, which is always re-extracted with
// the caller.
//
// Documented ceilings:
//   - A store without an exact name lookup (PostgreSQL) answers through
//     FindExact, at most findExactLimit rows: a name with more gets no
//     dispatch edges on an incremental run.
//   - Promoted methods are followed one embedded level in the same package only,
//     and a type whose methods are promoted is not an implementer of an interface
//     it satisfies that way.
//   - An interface's embedded interfaces are followed to a fixed depth
//     (maxEmbedDepth); an embedded interface outside the run is not expanded.
//   - A renamed or removed target leaves an edge from an unchanged importer
//     pointing at a name that no longer exists. The orphan sweep in indexDir
//     removes it, because the target is no longer an element.
//   - The module root is directory "." in the module table, so an import of the
//     root package links to it there. The suffix fallback never links it: the
//     root is not in its last-element index.
//   - The module table is read per run, but a go.mod change is not an indexed
//     change. Packages the run does not re-extract keep the edges they got from
//     the table they were indexed with. The extractor version bump re-resolves
//     stores once; a later go.mod edit is picked up with the next change to the
//     packages it covers.
//   - Dot imports (import . "p"): an exported unqualified name is looked up in
//     p as well as in the file's own package (addDotNames).
//   - Testdata directories take no cross-package links: they are not packages of
//     the module (goPackageDirs), so their declarations are left out of the
//     name, declaration and import tables. Their own lookups of the module are
//     recorded and linked again as for any other directory.
//   - An upgrade that the time budget cuts short leaves the interface records of
//     the directories not yet re-extracted empty until the upgrade finishes.
const (
	// findExactLimit is the row cap store.FindExact applies (SQLite and PostgreSQL).
	findExactLimit = 200
	// declKVNamespace holds, per directory, the newline-joined lines that
	// declLines writes: the interfaces, method sets and constructor results of its Go types.
	declKVNamespace = "go-iface-methods"

	qualifiedConf = 0.8
	methodConf    = 0.4
	dispatchConf  = 0.3

	maxDispatchCandidates = 6
	maxEmbedDepth         = 4
)

// stdlibCommonMethods are method names so common across the standard library
// and ordinary code that an interface-dispatch link on them would be a guess.
var stdlibCommonMethods = map[string]bool{
	"Close": true, "String": true, "Error": true, "Read": true, "Write": true,
	"Len": true, "Less": true, "Swap": true, "Get": true, "Set": true, "Add": true,
	"Run": true, "Stop": true, "Start": true, "Do": true, "Next": true, "Done": true,
	"Err": true, "Name": true, "Type": true, "Value": true, "Key": true, "ID": true,
	"Init": true, "Reset": true, "Clone": true, "Copy": true, "Keys": true,
	"Values": true, "Parse": true, "Open": true, "Load": true, "Save": true,
	"Handle": true, "Call": true, "New": true, "Fatal": true, "Fatalf": true,
	"Errorf": true, "Log": true, "Logf": true, "Query": true, "Exec": true,
	"Scan": true, "Send": true, "Flush": true, "Wait": true, "Cancel": true,
	"Push": true, "Pop": true, "Apply": true, "Update": true, "Delete": true,
	"Find": true, "Put": true,
}

// methodTarget is one candidate of a method seed.
type methodTarget struct {
	qn, resolution string
	conf           float64
}

// symRef is one Go element of the run, as cross-package resolution sees it.
type symRef struct {
	rel, qn, etype string
}

// nameHits is every Go element of one name across the module, indexed for the
// lookups a seed makes: methods is the dispatch scan, owners finds a method by
// its directory and owner type, and funcs lists the non-method elements of a
// directory. Each lookup costs its own candidates, not every ref of the name.
type nameHits struct {
	methods []symRef
	owners  map[[2]string][]symRef // (directory, owner type) -> its methods, one a platform
	types   map[string]bool        // qualified names that are types
	funcs   map[string][]string    // directory -> qualified names of its non-method elements
	capped  bool                   // a store lookup hit findExactLimit, so the refs may be incomplete
}

// newNameHits indexes the refs of one name, keeping their order. unit is the
// package directory of a file.
func newNameHits(refs []symRef, capped bool, unit func(string) string) nameHits {
	// One of these is kept for every name a seed asks for, most with no method
	// or no type: a map is made only when it gets an entry.
	h := nameHits{capped: capped}
	for _, r := range refs {
		dir := unit(r.rel)
		if r.etype != "method" {
			if h.funcs == nil {
				h.funcs = map[string][]string{}
			}
			h.funcs[dir] = append(h.funcs[dir], r.qn)
			if r.etype == "type" {
				if h.types == nil {
					h.types = map[string]bool{}
				}
				h.types[r.qn] = true
			}
			continue
		}
		h.methods = append(h.methods, r)
		k := [2]string{dir, ownerOf(r.qn)}
		if h.owners == nil {
			h.owners = map[[2]string][]symRef{}
		}
		h.owners[k] = append(h.owners[k], r)
	}
	return h
}

// crossIndex is the module-wide view one index run resolves cross-package seeds
// against. Its maps are filled before the directories are resolved.
type crossIndex struct {
	relink  map[string]bool     // directories to link again with no changed file
	named   goElementsNamer     // nil: the store has FindExact only
	used    map[string]bool     // lookups of the directory being resolved
	base    map[string][]string // last path element -> candidate directories
	changed map[string]bool     // directories this run re-extracts
	partial bool                // some directory is not re-extracted
	byName  map[string][]symRef // elements of the changed directories (pre-pass)
	decls   map[string]goDecls  // directory -> its type declarations (changed: all files; others: interface sets from KV)
	all     map[string]nameHits // per name, filled by prefetch
	mods    goModules           // module table; nil resolves imports by suffix (gomod.go)
	dirSet  map[string]bool     // the run's package directories, for the module table

	pkgs map[string]string // file -> its package clause (parsed files, and those of the variables followed)

	// strict is set while a receiver that starts at a package variable is typed:
	// a function or field that two files type differently then types nothing.
	strict bool

	// refsScanned counts the work of the name lookups: one per methodOf or
	// qualifiedTargets call, one per method ref implementers visits (test seam).
	refsScanned int

	sure map[string]map[string]int // staysOverCap: per key, the sure implementers by directory

	ts *tsProject // the run's TypeScript and JavaScript files (tsgraph.go)
}

// newCrossIndex builds the cross-package view of a run. changed are the
// directories with a changed file, lost those that a deleted file left. The
// directories to link again although no file of theirs changed are returned in
// relink.
func newCrossIndex(ctx context.Context, st Store, named goElementsNamer, dirCands map[string][]candidate, changed, lost map[string]bool, rd *gitobj.Reader, mods goModules) (*crossIndex, error) {
	cx := &crossIndex{
		base:    map[string][]string{},
		changed: map[string]bool{},
		relink:  map[string]bool{},
		byName:  map[string][]symRef{},
		decls:   map[string]goDecls{},
		pkgs:    map[string]string{},
		all:     map[string]nameHits{},
		mods:    mods,
		named:   named,
	}
	pending, _, err := st.KVGet(ctx, rootKVNamespace, relinkKVKey)
	if err != nil {
		return nil, err
	}
	if len(changed) == 0 && len(lost) == 0 && pending == "" {
		return cx, nil
	}
	maps.Copy(cx.changed, changed)
	for _, d := range append(splitLines(pending), slices.Collect(maps.Keys(lost))...) {
		if len(dirCands[d]) > 0 && !changed[d] {
			cx.relink[d], cx.changed[d] = true, true
		}
	}
	// Testdata is no package of the module (goPackageDirs), so its directories
	// are left out of every table here. They do look the module's packages up,
	// so they are linked again like any other (all).
	all := slices.Sorted(maps.Keys(dirCands))
	var dirs []string
	for _, d := range all {
		if !inTestdata(d) {
			dirs = append(dirs, d)
		}
	}
	cx.base = indexByLastElement(dirs)
	cx.dirSet = make(map[string]bool, len(dirs))
	for _, d := range dirs {
		cx.dirSet[d] = true
	}
	names := cx.importNames(dirCands, rd)
	ctx = context.WithValue(ctx, importNameKey{}, names)
	// The directories to read, and those that are gone: both may answer a
	// lookup differently than before.
	read := slices.Sorted(maps.Keys(cx.changed))
	var gone []string
	for d := range lost {
		if len(dirCands[d]) == 0 && !inTestdata(d) {
			gone = append(gone, d)
		}
	}
	read = append(read, gone...)
	// What was declared before tells what a removed method satisfied, in a
	// directory that is gone too.
	stored := map[string]string{}
	for _, d := range slices.Concat(dirs, gone) {
		v, _, err := st.KVGet(ctx, declKVNamespace, d)
		if err != nil {
			return nil, err
		}
		stored[d] = v
		cx.decls[d] = parseDeclLines(v)
	}
	differ := changes{keys: map[string]bool{}, moves: map[string][]methodMove{}}
	surfaces, decls := map[string]string{}, map[string]string{}
	parse := func(d string) error {
		if inTestdata(d) {
			return nil
		}
		found := newGoDecls()
		var surface []string
		var files []fileElements
		for _, c := range dirCands[d] {
			if c.lang != "go" || SpecialistClaim(c.rel) {
				continue
			}
			src, err := c.content(rd)
			if err != nil {
				if c.oid == "" {
					continue // unreadable: the directory loop reports it
				}
				return err
			}
			fe, err := goNames(ctx, c.rel, src)
			if err != nil {
				return err
			}
			// Only names and declarations are read below; a directory of many
			// programs would otherwise be held whole.
			for i := range fe.elements {
				e := &fe.elements[i]
				*e = indexedElem{qn: e.qn, name: e.name, etype: e.etype}
			}
			files = append(files, fileElements{rel: fe.rel, pkg: fe.pkg, build: fe.build, decls: fe.decls, elements: fe.elements})
		}
		solo := separatePrograms(files)
		for _, name := range names.clauses(d) {
			surface = append(surface, clauseLine+name)
		}
		for _, fe := range files {
			fe.decls.declaredIn(fe.rel, fe.pkg)
			cx.pkgs[fe.rel] = fe.pkg
			facts := ""
			if isTestFile(fe.rel) && strings.HasSuffix(fe.pkg, "_test") {
				found.xtest[fe.rel], facts = true, "\x01xtest"
			}
			if fe.build != "" {
				found.builds[fe.rel] = fe.build
				facts += "\x01" + fe.build
			}
			if solo[fe.rel] {
				// A program of its own is its own directory to the lookups.
				found.solo[fe.rel], cx.decls[fe.rel] = true, fe.decls
				facts += "\x01solo"
			} else {
				found.merge(fe.decls)
			}
			for _, e := range fe.elements {
				cx.byName[e.name] = append(cx.byName[e.name], symRef{rel: fe.rel, qn: e.qn, etype: e.etype})
				surface = append(surface, e.name+"\t"+e.qn+facts+"\t"+e.etype)
			}
		}
		found.dropUntyped()
		cx.decls[d] = found
		slices.Sort(surface)
		surfaces[d], decls[d] = strings.Join(surface, "\n"), found.declLines()
		return nil
	}
	record := func(d string) error {
		if err := putChanged(ctx, st, surfaceKVNamespace, d, surfaces[d]); err != nil {
			return err
		}
		return putChanged(ctx, st, declKVNamespace, d, decls[d])
	}
	// Only a directory this run does not read can miss a change. With none, as
	// on a first index, the records go out one by one instead of being held.
	depends := slices.ContainsFunc(all, func(d string) bool { return !cx.changed[d] })
	for _, d := range read {
		if err := parse(d); err != nil {
			return nil, err
		}
		if inTestdata(d) {
			continue
		}
		if !depends {
			if err := record(d); err != nil {
				return nil, err
			}
			delete(surfaces, d)
			delete(decls, d)
			continue
		}
		old, _, err := st.KVGet(ctx, surfaceKVNamespace, d)
		if err != nil {
			return nil, err
		}
		differ.add(d, old, surfaces[d], stored[d], decls[d])
	}
	if len(differ.keys) > 0 || len(differ.moves) > 0 {
		for _, d := range all {
			if cx.changed[d] {
				continue
			}
			used, _, err := st.KVGet(ctx, usesKVNamespace, d)
			if err != nil {
				return nil, err
			}
			stale, err := cx.answersMayDiffer(ctx, st, differ, d, splitLines(used))
			if err != nil {
				return nil, err
			}
			if stale {
				cx.relink[d], cx.changed[d] = true, true
				if err := parse(d); err != nil {
					return nil, err
				}
			}
		}
	}
	cx.partial = len(cx.changed) < len(dirCands)
	// What is left to link again is written before the records that showed it.
	if err := putChanged(ctx, st, rootKVNamespace, relinkKVKey, joinSorted(cx.relink)); err != nil {
		return nil, err
	}
	for _, d := range slices.Sorted(maps.Keys(surfaces)) {
		if err := record(d); err != nil {
			return nil, err
		}
	}
	return cx, nil
}

// importNames is what tells the extractor the names of the run's packages.
func (cx *crossIndex) importNames(dirCands map[string][]candidate, rd *gitobj.Reader) *importNames {
	return &importNames{cx: cx, cands: dirCands, rd: rd, seen: map[string][]string{}}
}

// prefetch fills cx.all for every qualified and method seed name of els. Only
// the store is queried, and only when some directory of the run is not
// re-extracted; a run that re-extracts everything answers from byName alone.
func (cx *crossIndex) prefetch(ctx context.Context, st Store, els []indexedElem) error {
	for _, e := range els {
		for _, s := range e.seeds {
			if s.Kind == "ident" {
				continue
			}
			if _, done := cx.all[s.Name]; done {
				continue
			}
			refs := slices.Clone(cx.byName[s.Name])
			capped := false
			if cx.partial {
				stored, limited, err := cx.storedRefs(ctx, st, s.Name)
				if err != nil {
					return err
				}
				refs, capped = append(refs, stored...), limited
				// The order a first index meets them: directory, then file.
				slices.SortStableFunc(refs, func(a, b symRef) int {
					return cmp.Or(strings.Compare(dirOf(a.rel), dirOf(b.rel)), strings.Compare(a.rel, b.rel))
				})
			}
			cx.all[s.Name] = newNameHits(refs, capped, cx.unit)
		}
	}
	return nil
}

// storedRefs are the Go elements named name of the directories this run does not
// re-extract, and whether a row cap may have cut them.
func (cx *crossIndex) storedRefs(ctx context.Context, st Store, name string) ([]symRef, bool, error) {
	rows, limited, err := cx.goElementsNamed(ctx, st, name)
	if err != nil {
		return nil, false, err
	}
	var out []symRef
	for _, r := range rows {
		d := dirOf(r.FilePath)
		if r.Name != name || r.Language != "go" || cx.changed[d] || inTestdata(d) {
			continue
		}
		out = append(out, symRef{rel: r.FilePath, qn: r.QualifiedName, etype: r.ElementType})
	}
	return out, limited, nil
}

// goElementsNamer is a store with an uncapped exact name lookup (SQLite).
type goElementsNamer interface {
	GoElementsNamed(ctx context.Context, name string) ([]store.Element, error)
}

// goElementsNamed returns the elements that can match name, and whether a row
// cap may have cut them: a store without the exact lookup only has FindExact.
func (cx *crossIndex) goElementsNamed(ctx context.Context, st Store, name string) ([]store.Element, bool, error) {
	if cx.named != nil {
		rows, err := cx.named.GoElementsNamed(ctx, name)
		return rows, false, err
	}
	rows, err := st.FindExact(ctx, name)
	return rows, len(rows) >= findExactLimit, err
}

// importDirs maps each import name of a file of the directory from to the
// directory of the run that holds the imported package. An import with no such
// directory (external or the module root), or with more than one, is left out.
func (cx *crossIndex) importDirs(imports map[string]string, from string) map[string]string {
	var out map[string]string
	for name, imp := range imports {
		d := cx.dirForImport(imp, from)
		if d == "" {
			continue
		}
		cx.use(clauseKey(d))
		if out == nil {
			out = map[string]string{}
		}
		out[name] = d
	}
	return out
}

// dirForImport returns the directory of the run's package that the import path
// names to a file of the directory from, or "" when none or more than one does.
// With a module table it is the module-boundary resolution of gomod.go; without
// one it is the longest candidate directory that the import path ends with (the
// fallback for a run no go.mod covers).
func (cx *crossIndex) dirForImport(imp, from string) string {
	cx.use(importKey(baseOf(imp)))
	if dirs := cx.lookupDirs(imp, from); len(dirs) == 1 {
		return dirs[0]
	}
	return ""
}

// lookupDirs is every directory imp may name, without the record of what was
// asked.
func (cx *crossIndex) lookupDirs(imp, from string) []string {
	if cx.mods != nil {
		return cx.mods.resolveFrom(imp, from, cx.dirSet)
	}
	best := ""
	for _, d := range cx.base[baseOf(imp)] {
		if (imp == d || strings.HasSuffix(imp, "/"+d)) && len(d) > len(best) {
			best = d
		}
	}
	if best == "" {
		return nil
	}
	return []string{best}
}

// indexByLastElement maps the last path element of each directory to the
// directories that end in it. The module root "." is not indexed.
func indexByLastElement(dirs []string) map[string][]string {
	base := map[string][]string{}
	for _, d := range dirs {
		if d != "." {
			b := baseOf(d)
			base[b] = append(base[b], d)
		}
	}
	return base
}

// qualifiedTargets are the exported, non-method elements named name in dir.
func (cx *crossIndex) qualifiedTargets(dir, name string) []string {
	if !token.IsExported(name) {
		return nil
	}
	cx.refsScanned++
	cx.use(qualKey(dir, name))
	return cx.all[name].funcs[dir]
}

// unit is what the lookups take for the package directory of rel: the directory,
// or the file when it is a program of its own.
func (cx *crossIndex) unit(rel string) string {
	if d := dirOf(rel); !cx.decls[d].solo[rel] {
		return d
	}
	return rel
}

// linkable reports whether a name of file from can mean a declaration of to.
func (cx *crossIndex) linkable(from, to string) bool {
	return linkable(from, to, cx.decls[dirOf(from)], cx.decls[dirOf(to)])
}

// methodTargets resolves one method seed of a file: the typed receiver's method
// or dispatch targets; an unknown receiver has none. A nil
// index (a caller without cross-package data) resolves nothing.
func (cx *crossIndex) methodTargets(file string, s goSeed) []methodTarget {
	if cx == nil {
		return nil
	}
	dir := cx.unit(file)
	t, ok := cx.receiverType(file, dir, s.Recv, 0)
	if !ok {
		return nil
	}
	targets := cx.typedTargets(file, dir, t, s.Name)
	if s.Recv.Var && len(cx.decls[cx.typeDir(s.Recv.Type, dir)].vars[s.Recv.Type.Name]) > 0 {
		// A folder of programs has one method name in several package clauses:
		// a variable's type is of its own.
		targets = slices.DeleteFunc(targets, func(m methodTarget) bool {
			to, _, _ := strings.Cut(m.qn, "::")
			return dirOf(to) == dirOf(file) && cx.basePkg(to) != cx.basePkg(file)
		})
	}
	return targets
}

// receiverType is the static type of a receiver, as far as the syntax and the
// run's declarations give it. file is the file that writes r, dir its
// directory, and depth counts the package variables followed to get here.
func (cx *crossIndex) receiverType(file, dir string, r recvRef, depth int) (typeRef, bool) {
	var t typeRef
	var isVar, ok bool
	if r.Var {
		t, isVar, ok = cx.varType(file, dir, r.Type, depth)
	}
	if isVar {
		defer func(was bool) { cx.strict = was }(cx.strict)
		cx.strict = true
	} else {
		if r.Var && r.Elem != "" {
			return typeRef{}, false // a type is not indexed: T[x] instantiates it
		}
		t, ok = cx.baseType(dir, r)
	}
	if ok && r.Method != "" {
		t, ok = cx.methodResult(dir, t, r.Method, r.Index)
	}
	if ok && r.Field != "" {
		t, ok = cx.fieldType(dir, t, r.Field)
	}
	if ok && r.Elem != "" {
		t, ok = cx.elemType(dir, t, r.Elem)
	}
	for _, step := range strings.Fields(r.Then) {
		if !ok {
			break
		}
		if name, isCall := strings.CutPrefix(step, "()"); isCall {
			t, ok = cx.methodResult(dir, t, name, 0)
		} else {
			t, ok = cx.fieldType(dir, t, step[1:])
		}
	}
	return t, ok
}

// basePkg is the package clause of file, that of an external test package as
// the package it tests.
func (cx *crossIndex) basePkg(file string) string {
	return strings.TrimSuffix(cx.pkgs[file], "_test")
}

// varType is the type of the package variable that a file of dir names t (t.Path
// set for an imported package's). isVar says the name is a variable there; ok
// that every declaration the file can mean gives the same known type: builds
// that declare it differently type nothing.
func (cx *crossIndex) varType(file, dir string, t typeRef, depth int) (typ typeRef, isVar, ok bool) {
	vdir := cx.typeDir(t, dir)
	if vdir == "" {
		return typeRef{}, false, false
	}
	cx.use(varKey(vdir, t.Name))
	vars := cx.visibleVars(file, dir, vdir, t)
	if len(vars) == 0 {
		return typeRef{}, false, false
	}
	if depth > maxEmbedDepth {
		return typeRef{}, true, false
	}
	defer func(was bool) { cx.strict = was }(cx.strict)
	cx.strict = true
	for i, v := range vars {
		cx.pkgs[v.file] = v.pkg // not parsed when its directory is unchanged
		vt, known := cx.receiverType(v.file, vdir, decodeRef(v.ref), depth+1)
		if !known || i > 0 && vt != typ {
			return typeRef{}, true, false
		}
		typ = vt
	}
	if typ.Path == "" {
		typ.Path = t.Path
	}
	return typ, true, true
}

// visibleVars are the declarations in vdir of the variable t that a file of dir
// can mean. An unqualified name is of the file's own package clause; an external test
// package that declares none reads the exported one, as a dot import does. A
// package cannot import another directory's test files.
func (cx *crossIndex) visibleVars(file, dir, vdir string, t typeRef) []goVar {
	decls := cx.decls[vdir]
	all := decls.vars[t.Name]
	if len(all) == 0 {
		return nil
	}
	from := cx.pkgs[file]
	tested, xtest := strings.CutSuffix(from, "_test")
	var own, dotted []goVar
	for _, v := range all {
		if vdir != dir && isTestFile(v.file) || !cx.linkable(file, v.file) {
			continue
		}
		switch {
		case t.Path != "":
			if !strings.HasSuffix(v.pkg, "_test") {
				own = append(own, v)
			}
		case v.pkg == from:
			own = append(own, v)
		case xtest && v.pkg == tested && token.IsExported(t.Name):
			dotted = append(dotted, v)
		}
	}
	if len(own) == 0 {
		return dotted
	}
	return own
}

// promoted looks for a member of type t, written in dir, on t and then on the
// types it embeds, the shallowest first. look sees each type with its package's
// directory; declared says the type has the member, result is what it gives.
// Two types at the same depth that have it make the member ambiguous. A result
// without a package path is in the package of the type that declares it.
func (cx *crossIndex) promoted(dir string, t typeRef, look func(tdir, name string) (result typeRef, declared bool)) (typeRef, bool) {
	level := []typeRef{t}
	for depth := 0; depth <= maxEmbedDepth && len(level) > 0; depth++ {
		var next []typeRef
		var found []typeRef
		for _, t := range level {
			tdir := cx.typeDir(t, dir)
			if tdir == "" {
				continue
			}
			cx.use(typeKey(tdir, t.Name))
			if out, ok := look(tdir, t.Name); ok {
				if out.Path == "" {
					out.Path = t.Path
				}
				found = append(found, out)
				continue
			}
			decls := cx.decls[tdir]
			for _, e := range slices.Concat(decls.structs[t.Name].embedded, decls.ifaces[t.Name].embeds) {
				if e.Path == "" {
					e.Path = t.Path
				}
				next = append(next, e)
			}
		}
		if len(found) > 0 {
			return found[0], len(found) == 1 && found[0].Name != ""
		}
		level = next
	}
	return typeRef{}, false
}

// fieldType is the type of field name of type t, written in dir.
func (cx *crossIndex) fieldType(dir string, t typeRef, name string) (typeRef, bool) {
	return cx.promoted(dir, t, func(tdir, owner string) (typeRef, bool) {
		out, ok := cx.decls[tdir].structs[owner].fields[name]
		if cx.strict && cx.decls[tdir].split[owner+"."+name] {
			out = typeRef{}
		}
		return out, ok
	})
}

// elemType is the element type of container t, written in dir: "[]T" itself, or
// a named container type.
func (cx *crossIndex) elemType(dir string, t typeRef, kind string) (typeRef, bool) {
	if name, ok := strings.CutPrefix(t.Name, kind); ok {
		return typeRef{Path: t.Path, Name: name}, true
	}
	tdir := cx.typeDir(t, dir)
	if tdir == "" {
		return typeRef{}, false
	}
	cx.use(typeKey(tdir, t.Name))
	elem, ok := cx.decls[tdir].structs[t.Name].fields[kind]
	if ok && elem.Path == "" && tdir != dir {
		elem.Path = t.Path
	}
	return elem, ok
}

// baseType is the type of the value a recvRef starts from, before its method
// call or field.
func (cx *crossIndex) baseType(dir string, r recvRef) (typeRef, bool) {
	switch {
	case r.Qual != "":
		// A function of an imported package: external when the package is not in
		// the run; otherwise its result, whose unqualified type is in that package.
		of := cx.dirForImport(r.Qual, dir)
		if of == "" {
			return typeRef{Path: r.Qual, Name: r.Ctor}, true
		}
		t, ok := cx.resultOf(of, r.Ctor, r.Index)
		if t.Path == "" {
			t.Path = r.Qual
		}
		if !ok && cx.isType(of, r.Ctor) {
			return typeRef{Path: r.Qual, Name: r.Ctor}, true // a conversion
		}
		return t, ok
	case r.Ctor != "":
		t, ok := cx.resultOf(dir, r.Ctor, r.Index)
		if !ok && cx.isType(dir, r.Ctor) {
			return typeRef{Name: r.Ctor}, true
		}
		return t, ok
	case r.Type.Name != "":
		return r.Type, true
	}
	return typeRef{}, false
}

// isType reports whether name is a type of dir that a receiver can be converted
// to: one with methods, or whose members are known.
func (cx *crossIndex) isType(dir, name string) bool {
	cx.use(typeKey(dir, name))
	d := cx.decls[dir]
	_, isStruct := d.structs[name]
	return isStruct || len(d.methods[name]) > 0
}

// methodResult is result index of method name of type t, written in dir.
func (cx *crossIndex) methodResult(dir string, t typeRef, name string, index int) (typeRef, bool) {
	return cx.promoted(dir, t, func(tdir, owner string) (typeRef, bool) {
		cx.use(methodKey(tdir, owner, name))
		d := cx.decls[tdir]
		if !slices.Contains(d.methods[owner], name) && !slices.Contains(d.ifaces[owner].methods, name) {
			return typeRef{}, false
		}
		out, _ := cx.resultOf(tdir, owner+"."+name, index)
		return out, true
	})
}

// resultOf is result index of function fn declared in dir, when its type is a
// type name.
func (cx *crossIndex) resultOf(dir, fn string, index int) (typeRef, bool) {
	cx.use(funcKey(dir, fn))
	results := cx.decls[dir].ctors[fn]
	if index >= len(results) || results[index].Name == "" || cx.strict && cx.decls[dir].split[fn] {
		return typeRef{}, false
	}
	return results[index], true
}

// typeDir is the directory of the package a type is declared in, or "" for a
// package outside the run. dir is the directory the reference is written in.
func (cx *crossIndex) typeDir(t typeRef, dir string) string {
	if t.Path == "" {
		return dir
	}
	return cx.dirForImport(t.Path, dir)
}

// typedTargets resolves name on a receiver of known type t, written in file of
// directory dir.
func (cx *crossIndex) typedTargets(file, dir string, t typeRef, name string) []methodTarget {
	tdir := cx.typeDir(t, dir)
	if tdir == "" {
		return nil
	}
	// An interface is checked first: its declared method specs are method
	// elements owned by it, so methodOf would otherwise return a spec as if it
	// were a concrete method and drop the implementers.
	if slices.Contains(cx.ifaceMethods(tdir, t.Name, 0), name) {
		return cx.ifaceTargets(file, dir, tdir, t.Name, name)
	}
	if qns := cx.methodsOf(file, tdir, t.Name, name); len(qns) > 0 {
		return byName(qns)
	}
	// Promoted from an embedded type.
	var qns []string
	cx.promoted(dir, t, func(edir, owner string) (typeRef, bool) {
		out := cx.methodsOf(file, edir, owner, name)
		qns = append(qns, out...)
		_, field := cx.decls[edir].structs[owner].fields[name] // it hides what is embedded deeper
		return typeRef{}, len(out) > 0 || field
	})
	return byName(qns)
}

func byName(qns []string) []methodTarget {
	out := make([]methodTarget, len(qns))
	for i, qn := range qns {
		out[i] = methodTarget{qn: qn, conf: methodConf, resolution: "method-by-name"}
	}
	return out
}

// ifaceTargets resolves name on a receiver of interface type iface of tdir, written
// in file of directory dir: the spec the interface declares (or embeds), and the
// implementers the run holds for it. Both are links at 0.3.
func (cx *crossIndex) ifaceTargets(file, dir, tdir, iface, name string) []methodTarget {
	// An inline literal is local to its file but has no declared name, so it
	// takes no same-package exemption for a stdlib-common method name.
	// Through another package's interface a common name says little on its own:
	// it links only when the interface asks for more than that one method.
	if stdlibCommonMethods[name] && (isIfaceLiteral(iface) || tdir != dir && len(cx.ifaceMethods(tdir, iface, 0)) < 2) {
		return nil
	}
	var out []methodTarget
	if qn, ok := cx.specOf(file, tdir, iface, name, 0); ok {
		out = append(out, methodTarget{qn: qn, conf: dispatchConf, resolution: "interface-spec"})
	}
	for _, qn := range cx.implementers(name, file, tdir, iface) {
		out = append(out, methodTarget{qn: qn, conf: dispatchConf, resolution: "interface-dispatch"})
	}
	return out
}

// specOf is the spec element of method name that interface iface of dir declares,
// or that an interface it embeds declares (followed to maxEmbedDepth, as
// ifaceMethods follows embeds).
func (cx *crossIndex) specOf(file, dir, iface, name string, depth int) (string, bool) {
	cx.use(typeKey(dir, iface))
	decl, ok := cx.decls[dir].ifaces[iface]
	if !ok || depth > maxEmbedDepth {
		return "", false
	}
	if slices.Contains(decl.methods, name) {
		if qns := cx.methodsOf(file, dir, iface, name); len(qns) > 0 {
			return qns[0], true
		}
		return "", false
	}
	for _, e := range decl.embeds {
		if qn, ok := cx.specOf(file, cx.typeDir(e, dir), e.Name, name, depth+1); ok {
			return qn, true
		}
	}
	return "", false
}

// ifaceMethods is the method set of interface name of dir as far as the run knows
// it: its own methods and those of the interfaces it embeds.
func (cx *crossIndex) ifaceMethods(dir, name string, depth int) []string {
	cx.use(typeKey(dir, name))
	iface, ok := cx.decls[dir].ifaces[name]
	if !ok || depth > maxEmbedDepth {
		return nil
	}
	out := slices.Clone(iface.methods)
	for _, e := range iface.embeds {
		out = append(out, cx.ifaceMethods(cx.typeDir(e, dir), e.Name, depth+1)...)
	}
	return out
}

// hasMethods reports whether type owner of dir declares every method in need.
func (cx *crossIndex) hasMethods(dir, owner string, need []string) bool {
	have := cx.decls[dir].methods[owner]
	for _, m := range need {
		if !slices.Contains(have, m) {
			return false
		}
	}
	return true
}

// methodOf is the method owner.name declared in dir, if the module has one.
// methodsOf is the declarations of method name on type owner of dir that file
// can be built with.
func (cx *crossIndex) methodsOf(file, dir, owner, name string) []string {
	cx.refsScanned++
	cx.use(methodKey(dir, owner, name))
	var out []string
	for _, r := range cx.all[name].owners[[2]string{dir, owner}] {
		if cx.linkable(file, r.rel) {
			out = append(out, r.qn)
		}
	}
	return out
}

// implementers are the module's methods named name whose type has the whole
// method set of interface iface (of dir) that a call through it may reach, or nil
// when the call is not linked (see the package comment).
func (cx *crossIndex) implementers(name, file, dir, iface string) []string {
	hits := cx.all[name]
	need := cx.ifaceMethods(dir, iface, 0)
	callerTest := isTestFile(file)
	var out []string
	for _, r := range hits.methods {
		cx.refsScanned++
		if (!callerTest && isTestFile(r.rel)) || !cx.linkable(file, r.rel) || !cx.typeHas(r, need) {
			continue
		}
		out = append(out, r.qn)
		if len(out) > maxDispatchCandidates {
			break // over the cap, so the rest of the scan cannot change the answer
		}
	}
	capped := hits.capped || len(out) > maxDispatchCandidates
	cx.use(dispatchUse(name, need, capped))
	if capped || len(out) == 0 {
		return nil
	}
	return out
}

// typeHas reports whether the type of the method r has every method of need.
func (cx *crossIndex) typeHas(r symRef, need []string) bool {
	return cx.hasMethods(cx.unit(r.rel), ownerOf(r.qn), need)
}

// ownerOf is the owning type of an element's qualified name ("file.go::T.M" -> "T").
func ownerOf(qn string) string {
	_, after, _ := strings.Cut(qn, "::")
	owner, _, _ := strings.Cut(after, ".")
	return owner
}

func isTestFile(rel string) bool { return strings.HasSuffix(rel, "_test.go") }

// declLines encodes the declarations receiver typing reads as sorted tab-separated
// lines, the form a directory's KV record keeps: "Type\tm\tMethod" for an
// interface method, "Type\te\tImportPath\tName" for an embedded interface (an
// empty path for the package's own), "Type\tk\tMethod" for a method of a concrete
// type, "Type\tc\tKind\tImportPath\tName" for the element of a named container
// (read from other packages, unlike the fields of a struct) and "Func\tr\tIndex\tImportPath\tName" for a named result of a function.
func (d goDecls) declLines() string {
	var lines []string
	for t, iface := range d.ifaces {
		for _, m := range iface.methods {
			lines = append(lines, strings.Join([]string{t, "m", m}, "\t"))
		}
		for _, e := range iface.embeds {
			lines = append(lines, strings.Join([]string{t, "e", e.Path, e.Name}, "\t"))
		}
	}
	for t, names := range d.methods {
		for _, m := range names {
			lines = append(lines, strings.Join([]string{t, "k", m}, "\t"))
		}
	}
	for t, s := range d.structs {
		for name, e := range s.fields {
			kind := "f"
			if name == sliceOf || name == chanOf {
				kind = "c"
			}
			lines = append(lines, strings.Join([]string{t, kind, name, e.Path, e.Name}, "\t"))
		}
		for _, e := range s.embedded {
			lines = append(lines, strings.Join([]string{t, "E", e.Path, e.Name}, "\t"))
		}
	}
	for fn, results := range d.ctors {
		for i, r := range results {
			if r.Name != "" {
				lines = append(lines, strings.Join([]string{fn, "r", strconv.Itoa(i), r.Path, r.Name}, "\t"))
			}
		}
	}
	lines = append(lines, d.varLines()...)
	for name := range d.split {
		lines = append(lines, name+"\tz")
	}
	for rel, build := range d.builds {
		lines = append(lines, strings.Join([]string{rel, "b", build}, "\t"))
	}
	for rel := range d.solo {
		lines = append(lines, rel+"\ts")
	}
	for rel := range d.xtest {
		lines = append(lines, rel+"\tx")
	}
	slices.Sort(lines)
	return strings.Join(lines, "\n")
}

// encodeRef writes a ref as tab-separated fields, "" for an unknown one.
func encodeRef(r recvRef) string {
	if r == (recvRef{}) {
		return ""
	}
	mark := ""
	if r.Var {
		mark = "1"
	}
	return strings.Join([]string{r.Type.Path, r.Type.Name, mark, r.Field, r.Ctor, r.Qual, r.Method, strconv.Itoa(r.Index), r.Elem, r.Then}, "\t")
}

// decodeRef reads a ref of encodeRef back.
func decodeRef(v string) recvRef {
	f := strings.Split(v, "\t")
	if len(f) != 10 {
		return recvRef{}
	}
	index, err := strconv.Atoi(f[7])
	if err != nil {
		return recvRef{}
	}
	return recvRef{
		Type: typeRef{Path: f[0], Name: f[1]}, Var: f[2] != "", Field: f[3], Ctor: f[4],
		Qual: f[5], Method: f[6], Index: index, Elem: f[8], Then: f[9],
	}
}

// varLines writes, as "name\tv\tfile\tpackage\tref", the variables another package can
// read: the exported ones and those they are initialised from. One of unknown
// type has a line too, as it keeps another build's declaration from being taken
// alone.
func (d goDecls) varLines() []string {
	var lines []string
	var todo []string
	for name := range d.vars {
		if token.IsExported(name) {
			todo = append(todo, name)
		}
	}
	done := map[string]bool{}
	for len(todo) > 0 {
		name := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		if done[name] {
			continue
		}
		done[name] = true
		for _, v := range d.vars[name] {
			if r := decodeRef(v.ref); r.Var && r.Type.Path == "" {
				todo = append(todo, r.Type.Name)
			}
			lines = append(lines, strings.Join([]string{name, "v", v.file, v.pkg, v.ref}, "\t"))
		}
	}
	return lines
}

// isVarLine reports a line of varLines.
func isVarLine(f []string) bool { return len(f) >= 5 && f[1] == "v" }

// parseDeclLines reads a directory's KV record back into its declarations.
func parseDeclLines(v string) goDecls {
	d := newGoDecls()
	if v == "" {
		return d
	}
	for _, line := range strings.Split(v, "\n") {
		f := strings.Split(line, "\t")
		if isVarLine(f) {
			// name, "v", file, package and the ref, which holds tabs of its own
			v := strings.SplitN(line, "\t", 5)
			d.vars[v[0]] = append(d.vars[v[0]], goVar{file: v[2], pkg: v[3], ref: v[4]})
			continue
		}
		if len(f) == 2 && f[1] == "z" {
			d.split[f[0]] = true
			continue
		}
		if len(f) == 2 && (f[1] == "s" || f[1] == "x") {
			if f[1] == "s" {
				d.solo[f[0]] = true
			} else {
				d.xtest[f[0]] = true
			}
			continue
		}
		if len(f) == 3 && f[1] == "b" {
			d.builds[f[0]] = f[2]
			continue
		}
		switch {
		case len(f) == 3 && f[1] == "m":
			i := d.ifaces[f[0]]
			i.methods = append(i.methods, f[2])
			d.ifaces[f[0]] = i
		case len(f) == 4 && f[1] == "e":
			i := d.ifaces[f[0]]
			i.embeds = append(i.embeds, typeRef{Path: f[2], Name: f[3]})
			d.ifaces[f[0]] = i
		case len(f) == 3 && f[1] == "k":
			d.methods[f[0]] = append(d.methods[f[0]], f[2])
		case len(f) == 5 && (f[1] == "c" || f[1] == "f"):
			s := d.structs[f[0]]
			if s.fields == nil {
				s.fields = map[string]typeRef{}
			}
			s.fields[f[2]] = typeRef{Path: f[3], Name: f[4]}
			d.structs[f[0]] = s
		case len(f) == 4 && f[1] == "E":
			s := d.structs[f[0]]
			s.embedded = append(s.embedded, typeRef{Path: f[2], Name: f[3]})
			d.structs[f[0]] = s
		case len(f) == 5 && f[1] == "r":
			idx, err := strconv.Atoi(f[2])
			if err != nil || idx < 0 {
				continue
			}
			for len(d.ctors[f[0]]) <= idx {
				d.ctors[f[0]] = append(d.ctors[f[0]], typeRef{})
			}
			d.ctors[f[0]][idx] = typeRef{Path: f[3], Name: f[4]}
		}
	}
	return d
}
