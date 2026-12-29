package core

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/jsts"
	"github.com/FreePeak/LeanKG/internal/store"
	"github.com/FreePeak/LeanKG/internal/wordset"
)

// Who extends or implements a TypeScript class or interface. The graph holds
// the heads the indexer bound; a list is whole only when every other head of
// the project is shown to mean something else. So the heads are read again:
// one that names an heir under any of its names is an heir, one that names
// something else is done with, and one that cannot be told is a possible site.
// A computed base that spells none of the names can be an heir only when one of
// them is held as a value, so those are looked for too.

// heir is one of the family of the class or interface asked about.
type heir struct {
	el    store.Element
	depth int
	// extends: every link up to the seed is an "extends".
	extends bool
	listed  bool // a class or an interface: a row. An alias only links.
	line    int  // of the head that names its base
}

type heirSearch struct {
	lost  notRead // the files that could not be read
	e     *Engine
	ctx   context.Context
	reads qnReads
	scan  *index.TSScan
	sets  *wordset.Cache
	files []string
	seed  store.Element

	family map[string]*heir
	names  map[string]bool // the names a head may call one of the family
	// classes are those of names that are of a class: a value can hold no other.
	classes map[string]bool
	read    map[string]*jsts.Heritage
	broken  map[string]bool // files not read as what they are
	words   map[string]func([]string) bool
	open    map[string]bool // "<file>:<line>" of the heads that cannot be told
	opaque  map[string]bool // those of computed bases that spell no name
	graph   *importGraph
	gives   map[string]bool // modules whose default export is one of the family
	lazy    bool            // one of the family's modules is held as a value
	spaces  map[string][]string
	changed bool
}

type verdict uint8

const (
	headClear verdict = iota
	headHeir
	headOpen
	headOpaque
)

// scriptHeirs is the rows of the implementers of seed and what keeps them from
// being all. dirty are the uncommitted files.
func (e *Engine) scriptHeirs(ctx context.Context, reads qnReads, seed store.Element, dirty []string, keep func(string) bool) ([]Relation, unresolvedSites, error) {
	var out unresolvedSites
	scan, files, err := e.scriptScan(ctx)
	if err != nil {
		return nil, out, err
	}
	s := &heirSearch{e: e, ctx: ctx, reads: reads, scan: scan, files: files, seed: seed,
		family: map[string]*heir{seed.QualifiedName: {el: seed, extends: true}},
		names:  map[string]bool{seed.Name: true}, classes: map[string]bool{}, read: map[string]*jsts.Heritage{}, broken: map[string]bool{},
		words: map[string]func([]string) bool{}, open: map[string]bool{}, opaque: map[string]bool{},
		gives: map[string]bool{}, spaces: map[string][]string{}}
	if err := s.indexed(); err != nil {
		return nil, out, err
	}
	if scan == nil {
		out.Unverified = true
		return s.rows(keep), out, nil
	}
	// A new script file of the working folder can add an heir.
	for _, f := range dirty {
		if _, known := slices.BinarySearch(files, f); !known && index.IsScriptSource(f) {
			if _, err := os.Stat(filepath.Join(e.projectDir, filepath.FromSlash(f))); err == nil {
				s.files = append(s.files, f)
			}
		}
	}
	s.sets = e.words()
	defer s.sets.Save()
	for _, qn := range slices.Sorted(maps.Keys(s.family)) {
		s.class(s.family[qn].el)
	}
	if err := s.walk(); err != nil {
		return nil, out, err
	}
	held, err := s.computed()
	if err != nil {
		return nil, out, err
	}
	found := map[string]string{}
	for site := range s.open {
		if file, _ := splitSite(site); keep(file) {
			found[site] = ""
		}
	}
	out = e.listSites(out, found)
	if held != "" {
		out.Note = OneLine(held)
	}
	broken := map[string]bool{}
	for file := range s.broken {
		if keep(file) {
			broken[file] = true
		}
	}
	out.Unsearched = unreadNote(broken)
	// A file without a head holds no heir.
	left, err := e.unsearched(ctx, slices.Sorted(maps.Keys(s.names)), func(f string) bool {
		if !index.IsScriptSource(f) || !keep(f) {
			return false
		}
		src, _, err := s.sets.Read(f, nil)
		return err != nil || strings.Contains(string(src), "extends") || strings.Contains(string(src), "implements")
	})
	left = strings.Replace(left, "too large to index", "not indexed", 1)
	out.Unsearched = strings.Trim(out.Unsearched+"\n"+left, "\n")
	out.Unverified = out.Unsearched != ""
	out.notChecked(s.lost.note())
	return s.rows(keep), out, err
}

// indexed adds the heirs the graph holds.
func (s *heirSearch) indexed() error {
	for next := []string{s.seed.QualifiedName}; len(next) > 0; {
		qn := next[0]
		next = next[1:]
		rels, err := s.reads.Incoming(s.ctx, qn)
		if err != nil {
			return err
		}
		for _, r := range rels {
			if r.RelType != relImplements && r.RelType != relInherits || s.family[r.Source] != nil {
				continue
			}
			el, ok, err := elementByQN(s.ctx, s.reads, r.Source)
			if err != nil {
				return err
			}
			if ok && s.isHead(el) {
				s.add(el, qn, r.RelType == relImplements, el.LineStart)
				next = append(next, r.Source)
			}
		}
	}
	return nil
}

func (s *heirSearch) add(el store.Element, under string, implemented bool, line int) {
	from := s.family[under]
	s.family[el.QualifiedName] = &heir{el: el, depth: from.depth + 1, extends: from.extends && !implemented, listed: true, line: line}
	s.name(el.Name)
	if s.sets != nil {
		s.class(el)
	}
}

// class notes the name of el when it is a class.
func (s *heirSearch) class(el store.Element) {
	if as := s.declaredAs(el); as != "interface" && as != "type" {
		s.classes[el.Name] = true
	}
}

func (s *heirSearch) name(n string) {
	if n != "" && !s.names[n] {
		s.names[n], s.changed = true, true
	}
}

// isHead reports that el can name a base: a class or an interface, also one
// that shares its symbol with a value of its name.
func (s *heirSearch) isHead(el store.Element) bool {
	return isScriptType(el) || s.sets != nil && sharesType(s.heritage(el.FilePath), el)
}

// sharesType reports that el is a value beside a type of its name: one symbol
// stands for both.
func sharesType(h *jsts.Heritage, el store.Element) bool {
	return el.ElementType == "constant" && h != nil && h.Types[el.Name] != ""
}

// heritage is what file says of heritage, nil when it cannot be read.
func (s *heirSearch) heritage(file string) *jsts.Heritage {
	h, ok := s.read[file]
	if ok {
		return h
	}
	src, _, err := s.sets.Read(file, nil)
	s.lost.add(file, err)
	if err == nil {
		var whole bool
		h, whole = jsts.ReadHeritage(string(src), path.Ext(file) != ".ts")
		if !whole {
			s.broken[file] = true
		}
	}
	s.read[file], s.changed = h, true
	return h
}

// holds reports that file may spell one of the names.
func (s *heirSearch) holds(file string, names []string) bool {
	h := s.words[file]
	if h == nil {
		h = s.sets.Holder(file)
		s.words[file] = h
	}
	return h(names)
}

// walk reads every file that may spell one of the family's names, or may import
// one under a name of its own, until no new name and no new heir come of it.
func (s *heirSearch) walk() error {
	// The seed says whether its module gives it as the default.
	s.heritage(s.seed.FilePath)
	for s.changed = true; s.changed; {
		s.changed = false
		names := slices.Sorted(maps.Keys(s.names))
		for _, file := range s.files {
			if _, done := s.read[file]; !done && s.holds(file, names) {
				s.heritage(file)
			}
		}
		for _, file := range slices.Sorted(maps.Keys(s.read)) {
			if err := s.ctx.Err(); err != nil {
				return err
			}
			h := s.read[file]
			if h == nil {
				continue
			}
			for _, r := range h.Renames {
				if s.names[r[0]] && r[1] != "default" {
					s.name(r[1])
					s.classes[r[1]] = s.classes[r[1]] || s.classes[r[0]]
				}
			}
			for _, a := range h.Aliases {
				if slices.ContainsFunc(a.Of, func(of string) bool { return s.names[of] }) {
					s.name(a.Name)
				}
			}
			if i := slices.IndexFunc(h.Defaults, func(n string) bool { return s.names[n] }); i >= 0 {
				s.defaultOf(file, s.classes[h.Defaults[i]])
			}
			if err := s.judge(file, h); err != nil {
				return err
			}
		}
	}
	return nil
}

// defaultOf follows the importers of a module whose default export is one of
// the family: each names it as it likes.
func (s *heirSearch) defaultOf(module string, class bool) {
	if s.gives[module] {
		return
	}
	s.gives[module], s.changed = true, true
	if s.graph == nil {
		s.graph = s.e.narrower(s.ctx, s.scan, s.files).imports()
	}
	for _, by := range s.graph.importers[module] {
		h := s.heritage(by.from)
		if h == nil {
			continue
		}
		for _, local := range slices.Sorted(maps.Keys(h.Imports)) {
			if i := h.Imports[local]; i.Spec == by.spec && (i.Name == "default" || i.Name == "=") {
				s.name(local)
				s.classes[local] = s.classes[local] || class
			}
		}
		if slices.Contains(h.Passes, by.spec) {
			s.defaultOf(by.from, class)
		}
		src, _, err := s.sets.Read(by.from, nil)
		s.lost.add(by.from, err)
		if err == nil {
			if code, ok := jsts.ReadCode(string(src), path.Ext(by.from) != ".ts"); class && (!ok || code.HandsOnLazy(by.spec)) {
				s.lazy = true
			}
		}
	}
}

// judge sorts every head of file.
func (s *heirSearch) judge(file string, h *jsts.Heritage) error {
	for _, head := range h.Heads {
		for _, b := range head.Bases {
			v, under, err := s.base(file, h, b, head.Interface || b.Implements)
			if err != nil {
				return err
			}
			site := fmt.Sprintf("%s:%d", file, b.Line)
			// What is listed already needs no look at its other bases.
			if v != headHeir && head.Name != "" && !head.Nested && s.family[file+"::"+head.Name] != nil {
				continue
			}
			switch v {
			case headOpen:
				s.open[site] = true
			case headOpaque:
				// A type is named, never computed: its names tell.
				if !head.Interface && !b.Implements {
					s.opaque[site] = true
				}
			case headHeir:
				qn := file + "::" + head.Name
				el, ok, err := elementByQN(s.ctx, s.reads, qn)
				if err != nil {
					return err
				}
				// A class expression, or a declaration inside a function, has no
				// element of its own: its head is all there is to list.
				if head.Name == "" || !ok || !s.isHead(el) || head.Nested && (b.Line < el.LineStart || b.Line > el.LineEnd) {
					s.open[site] = true
					continue
				}
				if known := s.family[qn]; known == nil {
					s.add(el, under, b.Implements, b.Line)
					s.changed = true
				} else if qn != s.seed.QualifiedName && known.depth == s.family[under].depth+1 {
					known.line = b.Line
				}
			}
		}
	}
	return nil
}

// base says what one base of a head in file is to the family; under is the heir
// it names.
func (s *heirSearch) base(file string, h *jsts.Heritage, b jsts.Base, typed bool) (v verdict, under string, err error) {
	named := func(n string) bool { return s.names[n] }
	inArgs := slices.ContainsFunc(b.Args, named)
	spelled := inArgs || slices.ContainsFunc(b.Path, named)
	// wraps: a type clause on one of the language's utility types takes one of
	// the family as a type argument, so its members may be the family's. A
	// project alias as the head is unsure already.
	wraps := typed && !b.Call && len(b.Path) == 1 && jsts.PassesOn(b.Path[0]) && slices.ContainsFunc(b.TypeArgs, named)
	// unsure is what a base that cannot be told comes to: with a type argument
	// of the family, a generic alias may stand for it.
	unsure := func() verdict {
		if spelled || slices.ContainsFunc(b.TypeArgs, named) {
			return headOpen
		}
		return headOpaque
	}
	if len(b.Path) == 0 {
		return unsure(), "", nil
	}
	head, rest := b.Path[0], b.Path[1:]
	imported, isImport := h.Imports[head]
	top, isTop := h.Top[head]
	if isImport && isTop || (isImport || isTop) && h.Rebound[head] {
		return unsure(), "", nil
	}
	qn := ""
	switch {
	case isImport:
		name := imported.Name
		if name == "*" {
			if len(rest) == 0 {
				return unsure(), "", nil
			}
			name, rest = rest[0], rest[1:]
		}
		var external bool
		if qn, external = s.scan.Named(file, imported.Spec, name, rest); external {
			switch {
			case inArgs, wraps:
				return headOpen, "", nil
			case b.Call && slices.ContainsFunc(b.Args, func(a string) bool { return s.ofProject(file, h, a) }):
				return headOpaque, "", nil
			}
			return headClear, "", nil
		}
	case isTop:
		if len(rest) == 0 && (top == "class" || typed && h.Types[head] != "") {
			qn = file + "::" + head
		}
	case !h.Rebound[head]: // declared nowhere here: a global
		for _, qn := range slices.Sorted(maps.Keys(s.family)) {
			if el := s.family[qn].el; !b.Call && len(rest) == 0 && el.Name == head && s.scan.Global(el.FilePath) {
				// The language's own type of the name may be meant.
				if jsts.Builtin(head) {
					return headOpen, "", nil
				}
				return headHeir, qn, nil
			}
		}
		switch {
		case inArgs, wraps:
			return headOpen, "", nil
		case b.Call && slices.ContainsFunc(b.Args, func(a string) bool { return s.ofProject(file, h, a) }):
			return headOpaque, "", nil
		}
		return headClear, "", nil
	}
	if qn == "" || b.Call {
		return unsure(), "", nil
	}
	if s.family[qn] != nil {
		return headHeir, qn, nil
	}
	el, ok, err := elementByQN(s.ctx, s.reads, qn)
	if err != nil || !ok {
		return unsure(), "", err
	}
	// Where a type is named, a value of the name is not what is meant.
	as := s.declaredAs(el)
	if isScriptType(el) && as != "type" || typed && as == "interface" {
		return headClear, "", nil
	}
	return unsure(), "", nil
}

// ofProject reports that name may be a value of the project.
func (s *heirSearch) ofProject(file string, h *jsts.Heritage, name string) bool {
	if i, ok := h.Imports[name]; ok {
		_, external := s.scan.Named(file, i.Spec, i.Name, nil)
		return !external
	}
	_, top := h.Top[name]
	return top || h.Rebound[name]
}

// declaredAs is what el is declared as: "class", "interface", or "type" for a
// name that stands for another type as it is.
func (s *heirSearch) declaredAs(el store.Element) string {
	h := s.heritage(el.FilePath)
	switch {
	case h == nil:
		return ""
	case h.Types[el.Name] == "interface" || h.Types[el.Name] == "class":
		return h.Types[el.Name]
	case slices.ContainsFunc(h.Aliases, func(a jsts.Alias) bool { return a.Name == el.Name }):
		return "type"
	}
	return h.Types[el.Name]
}

// computed adds the computed bases that spell no name, when one of the family
// is held as a value or has its prototype linked; it says where that is.
func (s *heirSearch) computed() (held string, err error) {
	maps.DeleteFunc(s.classes, func(_ string, class bool) bool { return !class })
	if len(s.classes) == 0 {
		return "", nil
	}
	for _, file := range s.files {
		if _, done := s.read[file]; done {
			continue
		}
		src, _, err := s.sets.Read(file, nil)
		if err != nil {
			s.lost.add(file, err)
			continue
		}
		if text := string(src); strings.Contains(text, "extends") {
			if h := s.heritage(file); h != nil {
				if err := s.judge(file, h); err != nil {
					return "", err
				}
			}
		}
	}
	kept := map[string]bool{} // files that only had to be read for their computed bases
	names := slices.Sorted(maps.Keys(s.names))
	for _, file := range slices.Sorted(maps.Keys(s.read)) {
		h := s.read[file]
		if h == nil || !s.holds(file, names) {
			kept[file] = true
			continue
		}
		values := h.Values(s.classes)
		if !slices.ContainsFunc(values, func(v jsts.Held) bool { return !v.Base && (v.Prototype || len(s.opaque) > 0) }) {
			continue
		}
		for _, v := range s.inCode(file, h, values) {
			if v.Prototype {
				s.open[fmt.Sprintf("%s:%d", file, v.Line)] = true
			}
			if held == "" {
				held = fmt.Sprintf("%s is held as a value at %s:%d, so a computed base may be it", v.Name, file, v.Line)
			}
		}
	}
	// A file that spells none of the names is one that was not read only when
	// it may hold a computed base.
	for file := range s.broken {
		if kept[file] && len(s.opaque) == 0 && !s.holds(file, names) {
			delete(s.broken, file)
		}
	}
	if len(s.opaque) == 0 || held == "" && !s.lazy {
		return "", nil
	}
	maps.Copy(s.open, s.opaque)
	if held == "" {
		held = "a module of the family is imported as a value, so a computed base may be it"
	}
	return held, nil
}

// inCode is values without the bases of heads and the names in a type: a line
// that has as many uses of a name in types as it spells it outside of them
// holds it nowhere.
func (s *heirSearch) inCode(file string, h *jsts.Heritage, values []jsts.Held) []jsts.Held {
	uses, _ := s.scan.Uses(file)
	s.scan.Forget(file)
	type at struct {
		line int
		name string
	}
	spelled := map[at]int{}
	for _, v := range values {
		spelled[at{v.Line, v.Name}]++
	}
	return slices.DeleteFunc(values, func(v jsts.Held) bool {
		if v.Base || v.Prototype {
			return v.Base
		}
		typed := 0
		for _, u := range uses {
			if u.Type && u.Line == v.Line && (u.Name == v.Name || u.Name == h.Imports[v.Name].Name) {
				typed++
			}
		}
		return typed >= spelled[at{v.Line, v.Name}]
	})
}

// rows is the classes and interfaces of the family but the seed.
func (s *heirSearch) rows(keep func(string) bool) []Relation {
	var out []Relation
	for _, qn := range slices.Sorted(maps.Keys(s.family)) {
		m := s.family[qn]
		if qn == s.seed.QualifiedName || !m.listed || !keep(m.el.FilePath) {
			continue
		}
		if s.sets != nil && s.declaredAs(m.el) == "type" {
			continue // an alias links, and is nothing that implements
		}
		r := Relation{File: m.el.FilePath, Lines: []int{m.line}, Symbol: qn, Rel: relImplements, Depth: m.depth}
		if m.extends {
			r.Rel = relInherits
		}
		out = append(out, r)
	}
	return out
}
