package index

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"maps"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/FreePeak/LeanKG/internal/gitobj"
	"github.com/FreePeak/LeanKG/internal/jsts"
	"github.com/FreePeak/LeanKG/internal/store"
)

// TypeScript and JavaScript resolution. A use (internal/jsts) resolves through
// its file's own declarations, its imports and the exports of the module they
// name: relative paths, tsconfig "paths", workspace package names, "index" files,
// re-exports and CommonJS. A member use resolves when its receiver is this, a
// namespace import, a class, an object of functions, or a value whose class an
// annotation or "new" names. Nothing else is guessed: such a use makes no edge
// and stays open, and the query layer lists it (TSScan).
//
// Ceilings: no type inference (a receiver typed by an interface or returned by a
// call is open), no computed member names, and a value passed on and called
// under the parameter's name is only reported where it was passed.

// InTypeKey marks, in its metadata, an edge that only a type states: an impact
// walk follows it for some nodes alone.
const InTypeKey = "in_type"

const (
	tsModuleKind  = "module" // the element that owns a file's top-level uses
	tsModuleName  = "(module)"
	tsConf        = 0.9  // bound by scope or import
	tsTypedConf   = 0.85 // bound by a receiver's declared class
	tsMaxFollows  = 12   // re-export and base class chain
	tsMaxFileSize = maxIndexFileBytes
)

// IsScriptPath reports whether path is a TypeScript or JavaScript source.
func IsScriptPath(p string) bool {
	switch path.Ext(p) {
	case ".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs", ".mts", ".cts":
		return true
	}
	return false
}

func isScriptLang(lang string) bool {
	return lang == "ts" || lang == "tsx" || lang == "js" || lang == "jsx"
}

// scriptFlags is how jsts reads a file of the script language lang.
func scriptFlags(lang string) (jsx, typed bool) { return lang != "ts", lang == "ts" || lang == "tsx" }

// minified reports a generated bundle: nobody writes lines of this length
// throughout a file.
func minified(src []byte) bool { return len(src) > 500*(1+bytes.Count(src, []byte{'\n'})) }

// scriptElements is the TypeScript and JavaScript definitions tier, the same in
// every build. Without lines, a read for resolution only, no element has its
// text.
func scriptElements(rel, lang string, src []byte, lines []string) fileElements {
	var unread []string
	jsx, typed := scriptFlags(lang)
	var cli bool
	onProcess := bytes.Contains(src, []byte("process.on(")) || bytes.Contains(src, []byte("process.once("))
	want := entryWant(&unread, src, &cli)
	if minified(src) {
		want = nil // a bundle registers nothing of the repository's own
	}
	file := jsts.ParseSites(src, jsx, typed, want)
	defs := make([]indexDef, len(file.Defs))
	for i, d := range file.Defs {
		defs[i] = indexDef{Kind: d.Kind, Name: d.Name, StartLine: d.Start, EndLine: d.End, Owner: d.Owner}
	}
	top := 0
	for _, r := range file.Refs {
		if r.Def == -1 && (r.RecvKind == jsts.Bare && (r.Bind.Kind == jsts.Imported || r.Bind.Kind == jsts.Defined || ofSymbol(file, r.Bind)) ||
			r.RecvKind == jsts.Named && r.Bind.Kind != jsts.Unbound) {
			top = r.Line
			break
		}
	}
	if top > 0 {
		defs = append(defs, indexDef{Kind: tsModuleKind, Name: tsModuleName, StartLine: 1, EndLine: len(lines)})
	}
	fe := indexDefsToElements(rel, lang, defs)
	keepNames(rel, lang, file.Defs, defs, fe)
	if lines != nil {
		boundContent(fe.elements, lines)
		declarationsOnly(file.Defs, fe)
	}
	if top > 0 {
		// The file's text is its definitions'; the module element repeats none.
		m := &fe.elements[len(fe.elements)-1]
		m.content, m.docLen, m.parent = "", 0, -1
		for i := range fe.elements {
			if fe.elements[i].parent == len(fe.elements)-1 {
				fe.elements[i].parent = -1
			}
		}
	}
	addSymbols(rel, lang, file.Symbols, &fe, lines)
	fe.script, fe.unread, fe.cli, fe.onProcess, fe.gives = file, unread, cli, onProcess, gives(src)
	if file.Incomplete {
		fe.fallbackErr = errors.New("not parsed to its end, so no answer about a name in it is complete")
	}
	return fe
}

// ofSymbol reports that b is a name of f that a symbol declares.
func ofSymbol(f *jsts.File, b jsts.Binding) bool {
	switch b.Kind {
	case jsts.Declared:
		return true
	case jsts.Local, jsts.Loose:
		return b.Def > 0 && f.Values[b.Def-1].Sym > 0
	}
	return false
}

// addSymbols adds the elements of the declarations that are no definition after
// every other element of fe, which so keeps its name: constants before types,
// so a value and a type of one name are "N" and "N (2)".
func addSymbols(rel, lang string, symbols []jsts.Symbol, fe *fileElements, lines []string) {
	var order []int
	for _, kind := range []string{"constant", "type"} {
		for i, s := range symbols {
			// A type whose name is a value too is that value's element.
			if s.Kind == kind && s.Def == 0 && s.Twin == 0 {
				order = append(order, i)
			}
		}
	}
	if len(symbols) == 0 {
		return
	}
	defs := fe.elements
	used := make(map[string]bool, len(fe.elements))
	for _, e := range fe.elements {
		used[e.qn] = true
	}
	names := make([]string, len(order))
	for k, i := range order {
		names[k] = rel + "::" + symbols[i].Name
	}
	added := make([]indexedElem, len(order))
	fe.syms = make([]string, len(symbols))
	for k, qn := range uniqueQNs(used, names) {
		s := symbols[order[k]]
		added[k] = indexedElem{qn: qn, name: s.Name, etype: s.Kind, lang: lang, start: s.Start, end: max(s.Start, s.End), parent: -1, data: s.Data}
		fe.syms[order[k]] = qn
	}
	for i, s := range symbols {
		// The definitions come first of the elements, in their order.
		if d := int(s.Def); d > 0 && d <= len(defs) {
			fe.syms[i] = defs[d-1].qn
		} else if s.Twin > 0 {
			fe.syms[i] = fe.syms[s.Twin-1]
		}
	}
	if lines != nil {
		boundContent(added, lines)
	}
	fe.elements, fe.nsyms = append(fe.elements, added...), len(added)
}

// tsModule is one file as the resolver sees it.
type tsModule struct {
	rel  string
	file *jsts.File
	qns  []string // qualified name of file.Defs[i]
	syms []string // of file.Symbols[i], "" for one that was dropped
	top  string   // qualified name of the module element, "" without one
	bare bool     // the uses are dropped: full parses the file again for them
	// members is the definitions that have an owner, named the definitions by
	// name in order of their first line.
	members map[tsMember]int
	named   map[string][]int
	wraps   map[int]registrar // see wrappers
	// dual is the elements that are a type and a value; true: of a namespace.
	dual map[string]bool
	cli  bool // imports a command line library
	// onProcess: the text calls process.on or process.once.
	onProcess bool
	gives     bool // the text may give a tag an object, see gives
}

// A member is told apart by its owner's definition, at: two objects of one
// name each have their own. at is -1 where no definition holds it.
type tsMember struct {
	owner string
	at    int
	name  string
	// static: a static method, told apart from the instance one of its name.
	static bool
}

// holder is the innermost definition named owner around the line, or -1.
func (m *tsModule) holder(owner string, line int) int {
	list := m.named[owner]
	i := sort.Search(len(list), func(i int) bool { return m.file.Defs[list[i]].Start > line })
	for i--; i >= 0; i-- {
		if m.file.Defs[list[i]].End >= line {
			return list[i]
		}
	}
	return -1
}

// own is the definition that declares owner.name of the definition at in m.
// An instance has no static member.
func (m *tsModule) own(owner string, at int, name string, instance bool) (int, bool) {
	if !instance {
		if i, ok := m.members[tsMember{owner, at, name, true}]; ok {
			return i, true
		}
	}
	i, ok := m.members[tsMember{owner, at, name, false}]
	return i, ok
}

type tsProject struct {
	// records is the entry points of each linked file (tsentry.go), encoded.
	records map[string]string
	read    func(rel string) ([]byte, bool)
	files   map[string]string // script file -> language
	mods    map[string]*tsModule
	confs   map[string][]tsConfig      // directory -> its tsconfig and jsconfig files
	pkgs    map[string]tsPackage       // package.json name -> package
	deps    map[string]map[string]bool // directory -> what its package.json depends on
	// found holds finished export lookups, asked the ones of the lookup now
	// running (while asking): re-export cycles are walked once, not once per
	// path.
	found  map[tsKey]tsValue
	asked  map[tsKey]bool
	asking bool
	// named is what an import specifier of a directory names: a run asks once
	// per use, and every use of a file spells the same few.
	named       map[tsSpec]tsNamed
	stars       map[*tsModule]*tsStars  // barrel -> its `export *` by name
	configFiles map[string]tsConfigFile // configuration file -> what it says
	probed      map[string]string       // configuration file -> hash of what was read
	// ofTags is the objects whose "X.of" chains the lookup now running has
	// checked (tsservice.go); ofChecks counts the chains resolved.
	ofTags   map[tsOfKey]bool
	ofChecks int
	// keepUses keeps each parsed file's uses for TSScan. A run drops them once
	// linked, so its memory holds definitions and exports only.
	keepUses bool
	// Of a TSScan: want says that a file's uses will be asked, so that a parse
	// for another file's import keeps them; shared then holds the one parse of
	// such a file for both, and parses counts all.
	want func(rel string, src []byte) bool
	// services is what each service tag is given (tsservice.go); places the
	// lines it was read from, nil when it was loaded from the index.
	services map[string]map[string]string
	places   map[string][]string
	tagged   bool            // a file added declares a service tag
	ahead    map[string]bool // files kept with their uses before being asked for
	mu       sync.Mutex
	shared   map[string]func() ParsedScript
	parses   atomic.Int64
}

func newTSProject(read func(string) ([]byte, bool), files map[string]string) *tsProject {
	return &tsProject{read: read, files: files, mods: map[string]*tsModule{}, records: map[string]string{}, confs: map[string][]tsConfig{}, configFiles: map[string]tsConfigFile{}, found: map[tsKey]tsValue{}, asked: map[tsKey]bool{}, named: map[tsSpec]tsNamed{}, probed: map[string]string{}}
}

// repoReader reads any repo file the way the run reads its candidates.
func repoReader(root string, blobs []gitobj.Blob, rd *gitobj.Reader) func(string) ([]byte, bool) {
	oids := make(map[string]string, len(blobs))
	for _, b := range blobs {
		oids[b.Path] = b.OID
	}
	return func(rel string) ([]byte, bool) {
		if !filepath.IsLocal(filepath.FromSlash(rel)) {
			return nil, false
		}
		src, found, err := readGoModFile(root, rel, oids, rd) // reads any repo file
		return src, found && err == nil && len(src) <= tsMaxFileSize
	}
}

// RepoReader reads a file of the repository at root, by its relative path.
func RepoReader(root string) func(string) ([]byte, bool) { return repoReader(root, nil, nil) }

// scriptFiles is the script candidates of a run.
func scriptFiles(dirCands map[string][]candidate) map[string]string {
	out := map[string]string{}
	for _, cands := range dirCands {
		for _, c := range cands {
			if isScriptLang(c.lang) {
				out[c.rel] = c.lang
			}
		}
	}
	return out
}

// sym is the element of the symbol n, counted from 1, "" without one.
func (m *tsModule) sym(n int) string {
	if n > 0 && n <= len(m.syms) {
		return m.syms[n-1]
	}
	return ""
}

// valueSym is the element of the constant that declares what b names.
func (m *tsModule) valueSym(b jsts.Binding) string {
	if b.Def > 0 && b.Def <= len(m.file.Values) {
		return m.sym(int(m.file.Values[b.Def-1].Sym))
	}
	return ""
}

func (p *tsProject) add(rel string, fe fileElements) *tsModule {
	m := &tsModule{rel: rel, file: fe.script, syms: fe.syms, cli: fe.cli, onProcess: fe.onProcess, gives: fe.gives}
	for i := range fe.elements[:len(fe.elements)-fe.nsyms] {
		if fe.elements[i].etype == tsModuleKind {
			m.top = fe.elements[i].qn
			continue
		}
		m.qns = append(m.qns, fe.elements[i].qn)
	}
	m.members, m.named = map[tsMember]int{}, map[string][]int{}
	for i, s := range m.file.Symbols {
		if s.Both && m.syms[i] != "" {
			if m.dual == nil {
				m.dual = map[string]bool{}
			}
			m.dual[m.syms[i]] = m.dual[m.syms[i]] || s.Member
		}
	}
	for i, d := range m.file.Defs {
		p.tagged = p.tagged || d.Tag
		if d.Kind != "method" && i < len(m.qns) {
			m.named[d.Name] = append(m.named[d.Name], i)
		}
	}
	for _, list := range m.named {
		slices.SortStableFunc(list, func(a, b int) int { return m.file.Defs[a].Start - m.file.Defs[b].Start })
	}
	for i, d := range m.file.Defs {
		if d.Owner == "" || i >= len(m.qns) {
			continue
		}
		at := m.holder(d.Owner, d.Start)
		if _, ok := m.members[tsMember{d.Owner, at, d.Name, d.Static}]; !ok {
			m.members[tsMember{d.Owner, at, d.Name, d.Static}] = i
		}
	}
	p.mods[rel] = m
	return m
}

// module parses rel once; nil when it is no readable script of the run.
func (p *tsProject) module(rel string) *tsModule {
	if m, ok := p.mods[rel]; ok {
		return m
	}
	if _, ok := p.files[rel]; !ok {
		return nil
	}
	src, ok := p.read(rel)
	if !ok {
		src = nil
	}
	// Uses are most of a large project's memory, so only so many wait.
	if src != nil && p.want != nil && len(p.ahead) < wantAhead && p.want(rel, src) {
		p.ahead[rel] = true
		return p.keep(p.once(rel, src))
	}
	// A module read only to resolve an import keeps what it declares.
	s := p.parse(rel, src)
	if s.ok {
		s.fe.script.Release()
	}
	m := p.keep(s)
	if m != nil {
		m.bare = true
	}
	return m
}

// full is module with the uses of rel.
func (p *tsProject) full(rel string) *tsModule {
	m := p.module(rel)
	if m == nil || !m.bare {
		return m
	}
	if src, ok := p.read(rel); ok {
		if s := p.parse(rel, src); s.ok {
			m.file, m.bare = s.fe.script, false
		}
	}
	return m
}

// wantAhead bounds the files a scan holds with their uses before they are asked
// for.
const wantAhead = 512

// ParsedScript is one script file read and parsed, not yet part of a scan.
type ParsedScript struct {
	rel string
	fe  fileElements
	ok  bool
}

// parse parses the source of rel, nil when it could not be read. It changes
// nothing in p, so calls may run side by side.
func (p *tsProject) parse(rel string, src []byte) ParsedScript {
	out := ParsedScript{rel: rel}
	lang := p.files[rel]
	if lang == "" || src == nil || len(src) > tsMaxFileSize {
		return out
	}
	p.parses.Add(1)
	out.ok = recoverExtract(func() { out.fe = scriptElements(rel, lang, src, nil) }) == nil
	return out
}

// once is parse, run once for rel however many ask for it side by side, until
// the file is added to a scan.
func (p *tsProject) once(rel string, src []byte) ParsedScript {
	p.mu.Lock()
	f := p.shared[rel]
	if f == nil {
		f = sync.OnceValue(func() ParsedScript { return p.parse(rel, src) })
		if p.shared == nil {
			p.shared = map[string]func() ParsedScript{}
		}
		p.shared[rel] = f
	}
	p.mu.Unlock()
	return f()
}

// keep adds a parsed file to p and returns its module.
func (p *tsProject) keep(s ParsedScript) *tsModule {
	if !s.ok {
		p.mods[s.rel] = nil
		return nil
	}
	if !p.keepUses {
		s.fe.script.Release()
	}
	m := p.add(s.rel, s.fe)
	m.shed()
	return m
}

// tsValue is what a name resolves to: a definition, a whole module, a value the
// resolver cannot see into (open), or nothing of this project.
type tsValue struct {
	mod  *tsModule
	def  int  // definition of mod; -1 means mod itself
	open bool // unknown: it may be anything, including a target
	// built: a variable of the project that holds no definition and whose call
	// may run its code.
	built bool
	// instance: a variable of the class def, whose members are the class's but
	// which is not the class.
	instance bool
	// of: the class that the variable v is, is surely one of: its members are
	// those of v, while v itself stays what it is.
	of *tsValue
	// ofInstance: the members asked of the class are an instance's.
	ofInstance bool
	// made: what a variable of mod was set from, 1-based into its Exprs.
	made int32
	// sym: the symbol that declares the name, "" without one. A use of the name
	// is one of the symbol, whatever else it resolves to.
	sym string
}

var (
	tsNothing = tsValue{def: -1}
	tsOpen    = tsValue{def: -1, open: true}
)

func (v tsValue) isDef() bool    { return v.mod != nil && v.def >= 0 }
func (v tsValue) isModule() bool { return v.mod != nil && v.def < 0 && v.made == 0 }
func (v tsValue) isMade() bool   { return v.made > 0 }
func (v tsValue) qn() string     { return v.mod.qns[v.def] }
func (v tsValue) found() bool    { return v.mod != nil || v.sym != "" }

// target is the element v is: the definition, else the symbol.
func (v tsValue) target() string {
	if v.isDef() {
		return v.qn()
	}
	return v.sym
}

func (p *tsProject) value(m *tsModule, b jsts.Binding, depth int) tsValue {
	if depth > tsMaxFollows {
		return tsOpen
	}
	switch b.Kind {
	case jsts.Defined:
		if b.Def < len(m.qns) {
			return tsValue{mod: m, def: b.Def}
		}
	case jsts.Imported:
		return p.imported(m, b, "", depth)
	case jsts.Declared:
		return tsValue{def: -1, sym: m.sym(b.Def + 1)}
	case jsts.Loose:
		v := tsOpen
		if b.Made > 0 {
			v = p.given(m, b.Made, b.Name, depth+1)
		}
		v.sym = m.valueSym(b)
		if !v.isDef() {
			v.built = v.sym == "" && p.built(m, b)
		}
		return v
	case jsts.Local:
		sym := m.valueSym(b)
		built := sym == "" && p.built(m, b)
		if b.Made > 0 {
			return tsValue{mod: m, def: -1, made: b.Made, built: built, sym: sym}
		}
		return tsValue{def: -1, built: built, sym: sym}
	}
	return tsNothing
}

// typeSpace begins the name of an export that a type asks for.
const typeSpace = "\x00"

// imported is what b of m imports, space being typeSpace where a type is asked.
func (p *tsProject) imported(m *tsModule, b jsts.Binding, space string, depth int) tsValue {
	target, internal := p.resolve(m.rel, b.Spec)
	if target == nil {
		return tsValue{def: -1, open: internal}
	}
	if b.Name == "*" {
		if eq, ok := target.file.Exports["="]; ok {
			return p.value(target, eq, depth+1)
		}
		return tsValue{mod: target, def: -1}
	}
	return p.export(target, space+b.Name, depth+1)
}

// typed is what b of m is where a type is expected.
func (p *tsProject) typed(m *tsModule, b jsts.Binding, depth int) tsValue {
	if depth > tsMaxFollows {
		return tsOpen
	}
	var v tsValue
	switch b.Kind {
	case jsts.Imported:
		v = p.imported(m, b, typeSpace, depth)
	case jsts.Local, jsts.Loose:
		return tsNothing
	default:
		v = p.value(m, b, depth)
	}
	// A function or a variable is no type, so a type never names one.
	if v.isDef() && !v.isClass() {
		return tsNothing
	}
	return v
}

// built reports that b is a variable of m whose call may run code of the
// project: what its value is made of is not packages alone.
func (p *tsProject) built(m *tsModule, b jsts.Binding) bool {
	if b.Def == 0 || b.Def > len(m.file.Values) {
		return false
	}
	v := m.file.Values[b.Def-1]
	return v.Runs && (v.Specs == nil || slices.ContainsFunc(v.Specs, func(spec string) bool { return p.external(m.rel, spec) == "" }))
}

type tsKey struct {
	mod  *tsModule
	name string
}

// export is what module m exports as name.
func (p *tsProject) export(m *tsModule, name string, depth int) tsValue {
	k := tsKey{m, name}
	if v, ok := p.found[k]; ok {
		return v
	}
	if p.asked[k] {
		return tsNothing // an outer step of this lookup is at it, or has been
	}
	p.asked[k] = true
	if p.asking {
		return p.exportOf(m, name, depth)
	}
	p.asking = true
	v := p.exportOf(m, name, depth)
	p.asking = false
	// Clearing costs what the map once held, so a large one is not kept.
	if len(p.asked) > 8 {
		p.asked = map[tsKey]bool{}
	} else {
		clear(p.asked)
	}
	// A made value counts into a list that is cut down once the uses are dropped.
	if !v.isMade() {
		p.found[k] = v
	}
	return v
}

func (p *tsProject) exportOf(m *tsModule, name string, depth int) tsValue {
	if depth > tsMaxFollows {
		return tsOpen
	}
	bare, typed := strings.CutPrefix(name, typeSpace)
	read := p.value
	if typed {
		read = p.typed
		if b, ok := m.file.Types[bare]; ok {
			return read(m, b, depth)
		}
	}
	if b, ok := m.file.Exports[bare]; ok {
		v := read(m, b, depth)
		if c, ok := m.file.Instances[bare]; ok && !typed {
			if class := p.value(m, c, depth+1); class.isClass() {
				v.of = &class
			}
		}
		return v
	}
	if eq, ok := m.file.Exports["="]; ok {
		v := p.value(m, eq, depth+1)
		if bare == "default" {
			return v
		}
		return p.member(v, bare, depth+1)
	}
	// A module that was not read to its end may export anything.
	out := tsValue{def: -1, open: m.file.Incomplete}
	if bare != "default" {
		ask, open := p.starsToAsk(m, bare, depth)
		out.open = out.open || open
		for _, i := range ask {
			target, internal := p.resolve(m.rel, m.file.Stars[i])
			if target == nil {
				out.open = out.open || internal
				continue
			}
			v := p.export(target, name, depth+1)
			if v.found() {
				return v
			}
			out.open, out.built = out.open || v.open, out.built || v.built
		}
	}
	return out
}

// asReceiver is what the members of v are looked up in: its class when it is surely
// one of a class, else v itself.
func (v tsValue) asReceiver() tsValue {
	if v.of != nil {
		class := *v.of
		class.ofInstance = true
		return class
	}
	return v
}

// member is v.name.
func (p *tsProject) member(v tsValue, name string, depth int) tsValue {
	switch {
	case v.open || depth > tsMaxFollows:
		return tsOpen
	case v.isMade():
		return p.given(v.mod, v.made, name, depth+1)
	case v.isModule():
		return p.export(v.mod, name, depth+1)
	case !v.isDef():
		return tsNothing
	}
	d := v.mod.file.Defs[v.def]
	instance := v.ofInstance || v.instance
	// A member of the object it returns is no member of the function.
	if i, ok := v.mod.own(d.Name, v.def, name, instance); ok && !v.mod.file.Defs[i].Returned {
		return tsValue{mod: v.mod, def: i}
	}
	if base, ok := v.mod.file.Extends[d.Name]; ok && d.Kind == "class" {
		up := p.value(v.mod, base, depth+1)
		up.ofInstance = instance
		return p.member(up, name, depth+1)
	}
	// Put there by a spread, a shorthand, a mixin or an assignment.
	return tsOpen
}

// wellKnown are the globals whose members are never the project's.
var wellKnown = map[string]bool{"console": true, "Math": true, "JSON": true, "Object": true, "Array": true, "String": true, "Number": true, "Promise": true, "window": true, "document": true, "localStorage": true, "sessionStorage": true, "Date": true, "Symbol": true, "Reflect": true, "Intl": true, "navigator": true, "location": true, "performance": true, "crypto": true, "process": true, "Boolean": true, "RegExp": true, "Error": true, "vi": true, "expect": true}

// ref resolves one use of module m.
func (p *tsProject) ref(m *tsModule, r jsts.Ref) (tsValue, float64) {
	v, conf := p.useOf(m, r)
	if v.instance {
		open := tsOpen
		open.sym = v.sym
		return open, 0
	}
	return v, conf
}

// typeUse resolves one name of a type.
func (p *tsProject) typeUse(m *tsModule, r jsts.Ref) tsValue {
	if r.Bind.Kind == jsts.Unbound {
		return tsOpen
	}
	v := p.typed(m, r.Bind, 0)
	if r.RecvKind == jsts.Bare {
		return v
	}
	if r.Via != "" {
		for name := range strings.SplitSeq(r.Via, ".") {
			if !v.isModule() {
				break
			}
			v = p.export(v.mod, typeSpace+name, 0)
		}
	}
	switch {
	case v.isModule():
		return p.export(v.mod, typeSpace+r.Name, 0)
	case r.Bind.Kind == jsts.Imported && p.external(m.rel, r.Bind.Spec) != "":
		return tsNothing
	}
	// A member of a namespace, or of what one is merged with, is not followed.
	return tsOpen
}

func (p *tsProject) useOf(m *tsModule, r jsts.Ref) (tsValue, float64) {
	if r.Type {
		return p.typeUse(m, r), tsConf
	}
	switch r.RecvKind {
	case jsts.Bare:
		return p.value(m, r.Bind, 0), tsConf
	case jsts.This:
		return p.thisUse(m, r)
	case jsts.Named, jsts.Field, jsts.Typed:
		conf := tsConf
		if r.Bind.Type != "" {
			conf = tsTypedConf
		}
		switch r.Bind.Kind {
		case jsts.Unbound:
			if wellKnown[r.Bind.Name] {
				return tsNothing, 0
			}
			return tsOpen, 0
		case jsts.Local:
			if r.Bind.Made == 0 {
				return tsOpen, 0
			}
			conf = tsTypedConf
		}
		v := p.value(m, r.Bind, 0)
		if v.of != nil {
			conf = tsTypedConf
		}
		instance := v.of != nil || r.Bind.Type != ""
		v = v.asReceiver()
		// A typed name and "new T()" hold an instance of the class, not the class.
		v.ofInstance = v.ofInstance || r.Bind.Type != "" || r.RecvKind == jsts.Typed
		if r.Via != "" && (v.isDef() || v.isModule() || v.isMade()) {
			v = p.member(v, r.Via, 0)
			instance = instance || v.of != nil
			if v = v.asReceiver(); !v.isDef() && !v.isModule() {
				return tsOpen, 0
			}
		}
		// A member that the file writes may hold another function.
		if r.Rewritten && instance {
			return tsOpen, 0
		}
		if v.isDef() || v.isModule() || v.isMade() {
			return p.member(v, r.Name, 0), conf
		}
		// An imported name that is no definition: an external package is not the
		// project's; anything else of the project (a type, a created value) is open.
		if r.Bind.Kind == jsts.Imported {
			if target, internal := p.resolve(m.rel, r.Bind.Spec); target == nil && !internal {
				return tsNothing, 0
			}
		}
		return tsOpen, 0
	}
	return tsOpen, 0
}

// thisUse is "this.name" or "super.name". In a static member "this" is the class;
// where the member is not known and the class chain has both a static and an
// instance name, it is neither.
func (p *tsProject) thisUse(m *tsModule, r jsts.Ref) (tsValue, float64) {
	at := m.holder(r.Via, r.Line)
	in := func(instance bool) (tsValue, float64) {
		if i, ok := m.own(r.Via, at, r.Name, instance); ok && !r.Super {
			return tsValue{mod: m, def: i}, tsConf
		}
		if base, ok := m.file.Extends[r.Via]; ok {
			up := p.value(m, base, 0)
			up.ofInstance = instance
			return p.member(up, r.Name, 0), tsConf
		}
		return tsOpen, 0
	}
	if r.Side == jsts.InstanceSide {
		return in(true)
	}
	class := tsValue{mod: m, def: at}
	if r.Super {
		class = tsNothing
		if base, ok := m.file.Extends[r.Via]; ok {
			class = p.value(m, base, 0)
		}
	}
	static, found := p.static(class, r.Name, 0)
	if r.Side == jsts.StaticSide {
		if found {
			return static, tsConf
		}
		return in(false)
	}
	v, conf := in(true)
	switch {
	case !found:
		return v, conf
	case v.isDef():
		return tsOpen, 0
	}
	return static, tsConf
}

// static is the static method name of the class v, or of one that it extends.
func (p *tsProject) static(v tsValue, name string, depth int) (tsValue, bool) {
	if !v.isDef() || v.def < 0 || depth > tsMaxFollows {
		return tsNothing, false
	}
	d := v.mod.file.Defs[v.def]
	if i, ok := v.mod.members[tsMember{d.Name, v.def, name, true}]; ok {
		return tsValue{mod: v.mod, def: i}, true
	}
	if base, ok := v.mod.file.Extends[d.Name]; ok && d.Kind == "class" {
		return p.static(p.value(v.mod, base, depth+1), name, depth+1)
	}
	return tsNothing, false
}

// classDef is the class of m named name.
func (m *tsModule) classDef(name string) (tsValue, bool) {
	for i, d := range m.file.Defs {
		if d.Kind == "class" && d.Name == name && i < len(m.qns) {
			return tsValue{mod: m, def: i}, true
		}
	}
	return tsNothing, false
}

func (v tsValue) isClass() bool { return v.isDef() && v.mod.file.Defs[v.def].Kind == "class" }

// receiver is the class a member use is made on, "" when that is not known.
func (p *tsProject) receiver(m *tsModule, r jsts.Ref) string {
	v := tsNothing
	switch r.RecvKind {
	case jsts.This:
		v, _ = m.classDef(r.Via)
	case jsts.Named, jsts.Field, jsts.Typed:
		if r.Bind.Kind == jsts.Imported || r.Bind.Kind == jsts.Defined {
			v = p.value(m, r.Bind, 0)
			if r.Via != "" && (v.isDef() || v.isModule()) {
				v = p.member(v, r.Via, 0)
			}
		}
	}
	if !v.isClass() {
		return ""
	}
	return v.qn()
}

// lineage adds to classes the classes that the class v extends or implements,
// and reports whether it extends something the resolver cannot name.
func (p *tsProject) lineage(v tsValue, classes map[string]bool) (unknown bool) {
	m, name := v.mod, v.mod.file.Defs[v.def].Name
	follow := func(b jsts.Binding, extends bool) {
		to := p.value(m, b, 0)
		switch {
		case to.isClass():
			if !classes[to.qn()] {
				classes[to.qn()] = true
				unknown = p.lineage(to, classes) || unknown
			}
		case !extends || b.Kind == jsts.Unbound:
			// An interface, or a global.
		case b.Kind == jsts.Imported && p.external(m.rel, b.Spec) != "":
		default: // a mixin, a parameter, a namespace member
			unknown = true
		}
	}
	if b, ok := m.file.Extends[name]; ok {
		follow(b, true)
	}
	for _, b := range m.file.Implements[name] {
		follow(b, false)
	}
	return unknown
}

// source is the element that owns a use.
func (m *tsModule) source(r jsts.Ref) (qn, kind string) {
	if r.Def >= 0 && r.Def < len(m.qns) {
		return m.qns[r.Def], m.file.Defs[r.Def].Kind
	}
	if k := -2 - r.Def; k >= 0 && k < len(m.file.Symbols) {
		return m.sym(k + 1), m.file.Symbols[k].Kind
	}
	return m.top, tsModuleKind
}

// heritageEdges adds what each class, interface and alias says it is one of.
func (p *tsProject) heritageEdges(m *tsModule, set *edgeSet) {
	add := func(from string, b jsts.Binding, rel string) {
		if to := p.typed(m, b, 0).target(); from != "" && to != "" {
			set.add(store.Relationship{Source: from, Target: to, RelType: rel, Confidence: tsConf, Metadata: map[string]any{InTypeKey: true}})
		}
	}
	for _, class := range slices.Sorted(maps.Keys(m.file.Implements)) {
		if v, ok := m.classDef(class); ok {
			for _, b := range m.file.Implements[class] {
				add(v.qn(), b, "implements")
			}
		}
	}
	for _, class := range slices.Sorted(maps.Keys(m.file.Extends)) {
		if v, ok := m.classDef(class); ok {
			add(v.qn(), m.file.Extends[class], "inherits_from")
		}
	}
	for i, s := range m.file.Symbols {
		for _, b := range s.Bases {
			add(m.sym(i+1), b, "inherits_from")
		}
	}
}

// shed drops what no other file asks of m: of its sites all but those that can
// make a function a registrar (see findWrappers), and of the values it exports
// every argument that origin does not read. A run keeps each module to its end.
func (m *tsModule) shed() {
	f := m.file
	f.Supers = nil
	for i := range f.Symbols {
		f.Symbols[i].Bases = nil
	}
	var keep []jsts.Site
	for _, s := range f.Sites {
		if s.Decorator || !m.isFunction(s.Def) {
			continue
		}
		if args := s.Chain.Segs[s.Seg].Args; len(args) > 0 && (args[0].Param > 0 || strings.HasPrefix(args[0].Text, "this.")) {
			keep = append(keep, s)
		}
	}
	if f.Sites = keep; len(keep) == 0 {
		f.Props = nil
	}
	for name, c := range f.Made {
		f.Made[name] = lean(c)
	}
}

// lean is a copy of c with the arguments of the steps that carry a prefix.
func lean(c *jsts.Chain) *jsts.Chain {
	if c == nil {
		return nil
	}
	out := *c
	out.Made, out.Segs = lean(c.Made), slices.Clone(c.Segs)
	for i, s := range out.Segs {
		if !carriesPrefix(s.Name) {
			out.Segs[i].Args = nil
		}
	}
	return &out
}

func carriesPrefix(member string) bool {
	return member == "basePath" || member == "route" || member == "command"
}

// link computes the edges of a script file as soon as it is read, so that a
// run holds the uses of one file at a time and not of a whole directory.
func (p *tsProject) link(fe *fileElements) {
	if fe.script == nil {
		return
	}
	m := p.add(fe.rel, *fe)
	set := newEdgeSet()
	for _, e := range fe.elements {
		if e.parent >= 0 {
			set.add(store.Relationship{Source: fe.elements[e.parent].qn, Target: e.qn, RelType: "contains", Confidence: 1})
		}
	}
	var made []madeCall
	var seen []string
	// inType is, by source and target, whether only types mention the target.
	inType := map[[2]string]bool{}
	mention := func(src, to string, static bool) {
		k := [2]string{src, to}
		if old, ok := inType[k]; !ok || old {
			inType[k] = static
		}
	}
	for _, r := range m.file.Refs {
		v, conf := p.ref(m, r)
		src, kind := m.source(r)
		if r.Call && v.isDef() {
			if reg, ok := p.wrappers(v.mod)[v.def]; ok {
				made = append(made, madeCall{r.Line, r.Name, v.qn(), reg})
			}
		}
		if form := p.seenForm(m, r, v); form != "" && !slices.Contains(seen, form) {
			seen = append(seen, form)
		}
		if src == "" {
			continue
		}
		rel := "references"
		if r.Call && kind != "class" {
			rel = "calls"
		}
		if v.isDef() {
			set.addAt(store.Relationship{Source: src, Target: v.qn(), RelType: rel, Confidence: conf}, r.Line)
			if rel == "references" {
				mention(src, v.qn(), r.Static)
			}
		}
		if v.sym != "" {
			set.addAt(store.Relationship{Source: src, Target: v.sym, RelType: rel, Confidence: cmp.Or(conf, tsConf)}, r.Line)
			if rel == "references" {
				mention(src, v.sym, r.Static)
			}
		}
	}
	m.returnedEdges(set)
	p.heritageEdges(m, set)
	p.records[m.rel] = p.entries(m, fe.unread, made, seen)
	// What other files still ask of m is its wrappers and its Made: the sites,
	// which hold every argument, are dropped with the uses.
	p.wrappers(m)
	m.file.Sites = nil
	m.shed()
	m.file.Release()
	fe.rels = set.rels()
	for i, e := range fe.rels {
		if e.RelType == "references" && inType[[2]string{e.Source, e.Target}] {
			if e.Metadata == nil {
				fe.rels[i].Metadata = map[string]any{}
			}
			fe.rels[i].Metadata[InTypeKey] = true
		}
	}
}

// TSUse is one use in a script file, as the indexer resolves it.
type TSUse struct {
	Line   int
	Source string // the element holding the use, "" at a top level without one
	Target string // the element the use resolves to, "" when it does not
	Name   string // the name as used, or the property it was destructured from
	Open   bool   // the resolver cannot tell what it is
	Call   bool
	// Built: a call of a variable of the project that no element holds and that
	// may run its code.
	Built  bool
	Member bool // a property access
	Write  bool // the property is assigned to, not read
	Type   bool // a name that is looked up among the types
	Static bool // written in a type, so it runs no code
	// Ambient: a type name that the file neither declares nor imports, so that
	// only a declaration seen without an import can be it.
	Ambient bool
	// Calls that cannot reach the project: External is the npm or runtime
	// module called into, Builtin a global's member, Value a local value.
	External       string
	Builtin, Value bool
	On             string // the class a member use is made on, "" when not known
	Under          string // the property name the used value is stored under
	// Into is the definition of the project that the used value is handed to,
	// Prop the JSX attribute it is handed as, "..." for a spread. Local: the
	// value is a parameter or a local, handed on. Positional: it is returned in
	// an array, whose reader names it.
	Into, Prop        string
	Local, Positional bool
}

// TSScan resolves the uses of a project's script files from disk.
type TSScan struct{ p *tsProject }

// NewTSScan scans the indexed script files under root.
func NewTSScan(root string, files []string) *TSScan {
	scripts := map[string]string{}
	for _, f := range files {
		if IsScriptPath(f) {
			scripts[f] = strings.TrimPrefix(path.Ext(f), ".")
		}
	}
	p := newTSProject(repoReader(root, nil, nil), scripts)
	p.keepUses = true
	return &TSScan{p}
}

// Parse parses the source of rel for Add; calls may run side by side.
func (s *TSScan) Parse(rel string, src []byte) ParsedScript { return s.p.once(rel, src) }

// Add puts a parsed file into the scan, so that Uses does not parse it again.
// A file that is already there with its uses stays as it is.
func (s *TSScan) Add(f ParsedScript) {
	s.p.mu.Lock()
	delete(s.p.shared, f.rel)
	s.p.mu.Unlock()
	switch m := s.p.mods[f.rel]; {
	case m == nil:
		s.p.keep(f)
	case m.bare && f.ok:
		// Resolved against before it was wanted: it keeps its identity, which
		// finished lookups hold, and gets its uses.
		m.file, m.bare = f.fe.script, false
		m.shed()
	}
}

// Want says which files will be asked for their uses, so that one parsed to
// resolve an import of another keeps them and is not parsed again. It is called
// from the goroutine that resolves.
func (s *TSScan) Want(want func(rel string, src []byte) bool) {
	s.p.want, s.p.ahead = want, map[string]bool{}
}

// Parses is how many files the scan has parsed.
func (s *TSScan) Parses() int { return int(s.p.parses.Load()) }

// Forget drops the uses of rel, once they are read: the scan keeps what resolving
// other files needs, and parses rel again if its uses are asked again.
func (s *TSScan) Forget(rel string) {
	delete(s.p.ahead, rel)
	if m := s.p.mods[rel]; m != nil {
		m.file.Release()
		m.bare = true
	}
}

// Holding is how many files the scan holds with their uses.
func (s *TSScan) Holding() (n int) {
	for _, m := range s.p.mods {
		if m != nil && !m.bare {
			n++
		}
	}
	return n
}

// Partial reports that rel was not parsed to its end: Uses may lack some.
func (s *TSScan) Partial(rel string) bool {
	m := s.p.module(rel)
	return m != nil && m.file.Incomplete
}

// Global reports that what rel declares is seen without an import.
func (s *TSScan) Global(rel string) bool {
	m := s.p.module(rel)
	return m == nil || !m.file.Module || m.file.Augments
}

// LeftOut reports that rel has more types and constants than are read.
func (s *TSScan) LeftOut(rel string) bool {
	m := s.p.module(rel)
	return m != nil && m.file.LeftOut
}

// Ancestors is the classes that the class of the method qn of rel extends or
// implements: a call of its name on one of them may run it. unknown reports
// that one of them cannot be named, so a call on any class may.
func (s *TSScan) Ancestors(rel, qn string) (classes map[string]bool, unknown bool) {
	classes = map[string]bool{}
	m := s.p.module(rel)
	if m == nil {
		return classes, false
	}
	for i, d := range m.file.Defs {
		if i < len(m.qns) && m.qns[i] == qn && d.Owner != "" {
			if v, ok := m.classDef(d.Owner); ok {
				unknown = s.p.lineage(v, classes)
			}
		}
	}
	return classes, unknown
}

// Uses is the uses of rel; ok is false when the file cannot be read.
func (s *TSScan) Uses(rel string) (uses []TSUse, ok bool) {
	m := s.p.full(rel)
	if m == nil {
		return nil, false
	}
	under := map[int]string{}
	for _, st := range m.file.Stored {
		if st.Ref >= 0 {
			under[st.Ref] = st.Name
		}
	}
	handed := map[int]jsts.Handed{}
	for _, h := range m.file.Handed {
		handed[h.Ref] = h
	}
	for i, r := range m.file.Refs {
		v, _ := s.p.ref(m, r)
		u := TSUse{Line: r.Line, Name: r.Name, Call: r.Call, Member: r.RecvKind != jsts.Bare, Write: r.Write, Open: v.open, Type: r.Type, Static: r.Static}
		u.Source, _ = m.source(r)
		u.Ambient = r.Type && r.Bind.Kind == jsts.Unbound && r.Bind.Name == ""
		u.Under, u.Built = under[i], r.Call && v.built
		if !r.Type {
			u.On = s.p.receiver(m, r)
		}
		if h, ok := handed[i]; ok {
			u.Local = r.RecvKind == jsts.Bare && r.Bind.Kind == jsts.Local
			if h.Into < 0 {
				u.Positional = v.isDef()
			} else if to, _ := s.p.ref(m, m.file.Refs[h.Into]); to.isDef() {
				u.Into, u.Prop = to.qn(), h.Prop
			}
		}
		if r.RecvKind == jsts.Bare {
			switch r.Bind.Kind {
			case jsts.Loose:
				u.Name, u.Member = r.Bind.Name, true
			case jsts.Unbound:
				u.Open = true
			case jsts.Imported:
				if r.Bind.Name != "default" && r.Bind.Name != "*" {
					u.Name = r.Bind.Name
				}
			}
		}
		u.Target = v.target()
		if r.Call && u.Target == "" && !u.Open {
			switch {
			case r.RecvKind == jsts.Bare && r.Bind.Kind == jsts.Imported:
				u.External = s.p.external(m.rel, r.Bind.Spec)
			case r.RecvKind == jsts.Named && r.Bind.Kind == jsts.Imported:
				u.External = s.p.external(m.rel, r.Bind.Spec)
			case r.RecvKind == jsts.Named && r.Bind.Kind == jsts.Unbound:
				u.Builtin = wellKnown[r.Bind.Name]
			case r.RecvKind == jsts.Bare:
				u.Value = r.Bind.Kind == jsts.Local && !u.Built
			}
		}
		if u.Target != "" || u.Open || u.On != "" || u.External != "" || u.Builtin || u.Value || u.Into != "" || u.Built {
			uses = append(uses, u)
		}
	}
	return uses, true
}

// FrameworkCall is what in the code shows that a framework calls the method qn
// of rel: a NestJS decorator, or a lifecycle hook of a file that uses NestJS.
// "" when the code shows neither.
func (s *TSScan) FrameworkCall(rel, qn string) string {
	m := s.p.full(rel)
	if m == nil {
		return ""
	}
	i := slices.Index(m.qns, qn)
	if i < 0 || i >= len(m.file.Defs) || m.file.Defs[i].Kind != "method" {
		return ""
	}
	nest := func(b jsts.Binding) bool { return b.Kind == jsts.Imported && strings.HasPrefix(b.Spec, "@nestjs/") }
	for _, d := range m.file.Decorated {
		if d.Def != i {
			continue
		}
		for _, r := range m.file.Refs {
			if r.RecvKind == jsts.Bare && r.Name == d.Name && nest(r.Bind) {
				if _, ok := nestMethods[r.Bind.Name]; ok {
					return "@" + r.Bind.Name + " of " + r.Bind.Spec
				}
			}
		}
	}
	name := m.file.Defs[i].Name
	if lifecycleHooks[name] && (slices.ContainsFunc(m.file.Refs, func(r jsts.Ref) bool { return nest(r.Bind) }) ||
		slices.ContainsFunc(m.file.Implements[m.file.Defs[i].Owner], nest)) {
		return "the " + name + " lifecycle hook of NestJS"
	}
	return ""
}

// Exported is what the objects that rel exports hold: property name and the
// definition it is.
func (s *TSScan) Exported(rel string) map[string]string {
	out := map[string]string{}
	m := s.p.full(rel)
	if m == nil {
		return out
	}
	for _, st := range m.file.Stored {
		if st.Ref >= 0 {
			continue
		}
		if to := s.p.value(m, m.file.Exports[st.Name], 0).target(); to != "" {
			out[st.Name] = to
		}
	}
	return out
}

// external is spec when it names no module of the project, else "".
func (p *tsProject) external(from, spec string) string {
	if target, internal := p.resolve(from, spec); target != nil || internal {
		return ""
	}
	return spec
}

// Module resolution.

// An implementation comes before the declarations written beside it.
var tsExtensions = []string{".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs", ".mts", ".cts", ".d.ts"}

// file is the script a repo-relative module path names, or "".
func (p *tsProject) file(to string) string {
	to = path.Clean(to)
	if _, ok := p.files[to]; ok {
		return to
	}
	bases := []string{to}
	switch ext := path.Ext(to); ext {
	case ".js", ".jsx", ".mjs", ".cjs": // TypeScript sources are imported by their output name
		bases = append(bases, strings.TrimSuffix(to, ext))
	}
	for _, b := range bases {
		for _, ext := range tsExtensions {
			if _, ok := p.files[b+ext]; ok {
				return b + ext
			}
		}
	}
	for _, ext := range tsExtensions {
		if f := path.Join(to, "index"+ext); p.files[f] != "" {
			return f
		}
	}
	return ""
}

// resolve is the module spec names from the file from. internal reports a spec
// that points into the project even when no module was found.
func (p *tsProject) resolve(from, spec string) (m *tsModule, internal bool) {
	k := tsSpec{path.Dir(from), spec}
	n, ok := p.named[k]
	if !ok {
		n.file, n.internal = p.locate(from, spec)
		// The uses that ask again are close together, so old names can go.
		if len(p.named) == tsMaxNamed {
			clear(p.named)
		}
		p.named[k] = n
	}
	if n.file == "" {
		return nil, n.internal
	}
	return p.module(n.file), true
}

// tsMaxNamed bounds the specifiers whose file is kept.
const tsMaxNamed = 1 << 12

// tsSpec is an import specifier as the files of dir write it.
type tsSpec struct{ dir, spec string }

// tsNamed is the file a specifier names, "" without one; internal says of such a
// one that it may still be of the project.
type tsNamed struct {
	file     string
	internal bool
}

// locate reads what spec names from the directory of from, and nothing else of
// from.
func (p *tsProject) locate(from, spec string) (file string, internal bool) {
	if strings.HasPrefix(spec, ".") {
		to := path.Join(path.Dir(from), spec)
		// "." , ".." and a trailing slash name a directory, never a file beside it.
		if last := path.Base(spec); last == "." || last == ".." || strings.HasSuffix(spec, "/") {
			to = path.Join(to, "index")
		}
		if f := p.file(to); f != "" {
			return f, true
		}
		// A stylesheet or an image is no module of the project.
		ext := path.Ext(spec)
		return "", ext == "" || IsScriptPath(spec)
	}
	f, aliased := p.alias(from, spec)
	if f == "" {
		var named bool
		f, named = p.packageFile(spec)
		// A name that nothing declares may be an alias this resolver does not
		// know: of a bundler, or of a configuration that comes from a package.
		internal = aliased || named || !p.declared(from, spec)
	}
	return f, internal
}

type tsConfig struct {
	base  string // directory "paths" are relative to
	hasB  bool   // baseUrl is set, so a bare spec may name a file under it
	paths map[string][]string
}

var trailingComma = regexp.MustCompile(`,(\s*[}\]])`)

// readJSON decodes a JSON file that may hold comments and trailing commas.
func (p *tsProject) readJSON(rel string, into any) bool {
	src, ok := p.probe(rel)
	if !ok {
		return false
	}
	clean := trailingComma.ReplaceAllString(stripComments(string(src), "js"), "$1")
	return json.Unmarshal([]byte(clean), into) == nil
}

func (p *tsProject) config(rel string, seen map[string]bool) []tsConfig {
	return p.appendConfig(nil, rel, seen)
}

// appendConfig adds to out what rel and the files behind it say. One list is
// filled: a list made at every step of a chain of "extends" is copied again at
// each step above it.
func (p *tsProject) appendConfig(out []tsConfig, rel string, seen map[string]bool) []tsConfig {
	if seen[rel] {
		return out
	}
	seen[rel] = true
	c, ok := p.configFiles[rel]
	if !ok {
		c = p.configFile(rel)
		p.configFiles[rel] = c
	}
	out = append(out, c.own...)
	for _, f := range c.next {
		out = p.appendConfig(out, f, seen)
	}
	return out
}

// tsConfigFile is what one configuration file says itself, and the files it
// extends or references.
type tsConfigFile struct {
	own  []tsConfig
	next []string
}

func (p *tsProject) configFile(rel string) (out tsConfigFile) {
	var c struct {
		Extends         any
		References      []struct{ Path string }
		CompilerOptions struct {
			BaseURL *string
			Paths   map[string][]string
		}
	}
	if !p.readJSON(rel, &c) {
		return out
	}
	dir := path.Dir(rel)
	own := tsConfig{base: dir, paths: c.CompilerOptions.Paths}
	if u := c.CompilerOptions.BaseURL; u != nil {
		own.base, own.hasB = path.Join(dir, *u), true
	}
	if own.hasB || own.paths != nil {
		out.own = append(out.own, own)
	}
	var next []string
	switch e := c.Extends.(type) {
	case string:
		next = append(next, e)
	case []any:
		for _, x := range e {
			if s, ok := x.(string); ok {
				next = append(next, s)
			}
		}
	}
	for _, r := range c.References {
		next = append(next, r.Path)
	}
	for _, n := range next {
		if !strings.HasPrefix(n, ".") {
			continue
		}
		f := path.Join(dir, n)
		if path.Ext(f) != ".json" {
			if _, ok := p.probe(f + ".json"); ok {
				f += ".json"
			} else {
				f = path.Join(f, "tsconfig.json")
			}
		}
		out.next = append(out.next, f)
	}
	return out
}

// alias resolves spec through the tsconfig "paths" and "baseUrl" nearest to
// from. matched reports that a path pattern took the spec.
func (p *tsProject) alias(from, spec string) (file string, matched bool) {
	for dir := path.Dir(from); ; dir = path.Dir(dir) {
		confs, ok := p.confs[dir]
		if !ok {
			seen := map[string]bool{}
			for _, name := range []string{"tsconfig.json", "jsconfig.json", "tsconfig.app.json"} {
				confs = append(confs, p.config(path.Join(dir, name), seen)...)
			}
			p.confs[dir] = confs
		}
		for _, c := range confs {
			// The longest matching prefix wins.
			best, star := "", ""
			for pattern := range c.paths {
				pre, post, wild := strings.Cut(pattern, "*")
				switch {
				case !wild && pattern == spec:
					best, star = pattern, ""
				case wild && len(spec) >= len(pre)+len(post) && strings.HasPrefix(spec, pre) && strings.HasSuffix(spec, post) && len(pattern) > len(best):
					best, star = pattern, spec[len(pre):len(spec)-len(post)]
				}
			}
			if best != "" {
				matched = matched || best != "*"
				for _, to := range c.paths[best] {
					if f := p.file(path.Join(c.base, strings.Replace(to, "*", star, 1))); f != "" {
						return f, true
					}
				}
			}
			if c.hasB {
				if f := p.file(path.Join(c.base, spec)); f != "" {
					return f, true
				}
			}
		}
		if dir == "." || dir == "/" {
			return "", matched
		}
	}
}

type tsPackage struct {
	dir     string
	exports any
	entries []string
}

// packages reads the package.json files at and above the script directories.
func (p *tsProject) packages() map[string]tsPackage {
	if p.pkgs != nil {
		return p.pkgs
	}
	p.pkgs, p.deps = map[string]tsPackage{}, map[string]map[string]bool{}
	dirs := map[string]bool{}
	for f := range p.files {
		for d := path.Dir(f); !dirs[d]; d = path.Dir(d) {
			dirs[d] = true
		}
	}
	for _, d := range slices.Sorted(maps.Keys(dirs)) {
		var j struct {
			Name, Source, Module, Main, Types string
			Exports                           any

			Dependencies, DevDependencies, PeerDependencies, OptionalDependencies map[string]any
		}
		if !p.readJSON(path.Join(d, "package.json"), &j) {
			continue
		}
		for _, deps := range []map[string]any{j.Dependencies, j.DevDependencies, j.PeerDependencies, j.OptionalDependencies} {
			if p.deps[d] == nil {
				p.deps[d] = map[string]bool{}
			}
			for name := range deps {
				p.deps[d][name] = true
			}
		}
		if j.Name != "" {
			p.pkgs[j.Name] = tsPackage{dir: d, exports: j.Exports, entries: []string{j.Source, j.Types, j.Module, j.Main}}
		}
	}
	return p.pkgs
}

// packageName is the package part of a bare spec.
func packageName(spec string) string {
	parts := strings.SplitN(spec, "/", 3)
	n := 1
	if strings.HasPrefix(spec, "@") {
		n = 2
	}
	return strings.Join(parts[:min(n, len(parts))], "/")
}

// nodeModules are the modules of the runtime that are imported by bare name.
var nodeModules = map[string]bool{"assert": true, "async_hooks": true, "buffer": true, "bun": true, "child_process": true, "cluster": true, "console": true, "constants": true, "crypto": true, "dgram": true, "diagnostics_channel": true, "dns": true, "domain": true, "events": true, "fs": true, "http": true, "http2": true, "https": true, "inspector": true, "module": true, "net": true, "os": true, "path": true, "perf_hooks": true, "process": true, "punycode": true, "querystring": true, "readline": true, "repl": true, "stream": true, "string_decoder": true, "timers": true, "tls": true, "tty": true, "url": true, "util": true, "v8": true, "vm": true, "wasi": true, "worker_threads": true, "zlib": true}

// declared reports a spec that is certainly outside the project: a module of
// the runtime ("node:fs", "virtual:x"), or a dependency that a package.json at
// or above from names.
func (p *tsProject) declared(from, spec string) bool {
	name := packageName(spec)
	if strings.Contains(spec, ":") || nodeModules[name] {
		return true
	}
	p.packages()
	for dir := path.Dir(from); ; dir = path.Dir(dir) {
		if p.deps[dir][name] {
			return true
		}
		if dir == "." || dir == "/" {
			return false
		}
	}
}

// packageFile resolves a spec that names a package of the project. named reports
// that the package is one.
func (p *tsProject) packageFile(spec string) (file string, named bool) {
	name := packageName(spec)
	pkg, ok := p.packages()[name]
	if !ok {
		return "", false
	}
	sub := strings.TrimPrefix(strings.TrimPrefix(spec, name), "/")
	var tries []string
	key, star := ".", ""
	if sub != "" {
		key = "./" + sub
	}
	if m, ok := pkg.exports.(map[string]any); ok {
		entry, found := m[key]
		if !found {
			for k, v := range m {
				pre, post, wild := strings.Cut(k, "*")
				if wild && len(key) >= len(pre)+len(post) && strings.HasPrefix(key, pre) && strings.HasSuffix(key, post) {
					entry, star = v, key[len(pre):len(key)-len(post)]
				}
			}
		}
		if entry == nil && sub == "" {
			entry = pkg.exports // a bare condition map
		}
		tries = exportTargets(entry, tries)
	} else if s, ok := pkg.exports.(string); ok && sub == "" {
		tries = append(tries, s)
	}
	if sub == "" {
		tries = append(append(tries, pkg.entries...), "src/index", "index")
	} else {
		tries = append(tries, "src/"+sub, sub)
	}
	for _, t := range tries {
		if t == "" {
			continue
		}
		if f := p.file(path.Join(pkg.dir, strings.Replace(t, "*", star, 1))); f != "" {
			return f, true
		}
	}
	return "", true
}

// exportTargets collects the paths of one package.json "exports" entry; the ones
// that are not in the index (build outputs) resolve to nothing.
func exportTargets(v any, out []string) []string {
	switch x := v.(type) {
	case string:
		out = append(out, x)
	case []any:
		for _, e := range x {
			out = exportTargets(e, out)
		}
	case map[string]any:
		for _, k := range slices.Sorted(maps.Keys(x)) {
			out = exportTargets(x[k], out)
		}
	}
	return out
}

// Locate is the script file spec names from the file from, "" without one;
// internal says of such a one that it may still be of the project.
func (s *TSScan) Locate(from, spec string) (file string, internal bool) {
	return s.p.locate(from, spec)
}

// Member reports that the definition qn of rel is a member of a class or object.
func (s *TSScan) Member(rel, qn string) bool {
	m := s.p.module(rel)
	if m == nil {
		return true
	}
	for i, d := range m.file.Defs {
		if i < len(m.qns) && m.qns[i] == qn && d.Owner != "" {
			return true
		}
	}
	return false
}

// Dual reports that the element qn of rel is a type and a value of one name, and
// member that a namespace declares it.
func (s *TSScan) Dual(rel, qn string) (dual, member bool) {
	if m := s.p.module(rel); m != nil {
		member, dual = m.dual[qn]
	}
	return dual, member
}
