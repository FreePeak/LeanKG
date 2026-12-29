package index

import (
	"iter"
	"slices"
	"strings"

	"github.com/FreePeak/LeanKG/internal/store"
)

// words is the whole identifiers of s in order, what `\w+` matches. A regexp
// that returns them as a list was a quarter of a run's discarded memory.
func words(s string) iter.Seq[string] {
	return func(yield func(string) bool) {
		start := -1
		for i := 0; i <= len(s); i++ {
			if i < len(s) && (s[i] == '_' || s[i] >= '0' && s[i] <= '9' || s[i]|0x20 >= 'a' && s[i]|0x20 <= 'z') {
				if start < 0 {
					start = i
				}
			} else if start >= 0 {
				if !yield(s[start:i]) {
					return
				}
				start = -1
			}
		}
	}
}

// callEdgeTypes are the edge types relationships() derives from element names.
// An incremental run replaces exactly these on an unchanged sibling; contains
// and every resource or framework edge stay as they are.
var callEdgeTypes = []string{"calls", "references"}

// graphEdgeTypes are every edge type the Go graph extraction writes (relations.go
// and packages.go). The per-run orphan sweep is limited to them: the specialist
// extractors (Hilt, Gradle, Android) write edges to synthetic targets that are
// neither elements nor files, and those edges must outlive the run.
var graphEdgeTypes = []string{"calls", "references", "contains", importsRelType}

// scriptEdgeTypes are those of a script file, which also states what a class or
// an interface is one of (tsProject.heritageEdges).
var scriptEdgeTypes = append(slices.Clip(callEdgeTypes), "implements", "inherits_from")

// edgeTypesOf are the edge types an incremental run replaces on fe.
func edgeTypesOf(fe fileElements) []string {
	if fe.script != nil {
		return scriptEdgeTypes
	}
	return callEdgeTypes
}

// callEdges keeps the edges of edgeTypesOf(fe) from its relationships() batch.
func callEdges(fe fileElements, rels []store.Relationship) []store.Relationship {
	types := edgeTypesOf(fe)
	var out []store.Relationship
	for _, r := range rels {
		if slices.Contains(types, r.RelType) {
			out = append(out, r)
		}
	}
	return out
}

// nameTable maps the element names of one directory to their qualified names,
// changed and unchanged files alike; call targets may live in any of them.
// forFile adds the cross-package view of one Go file.
type nameTable struct {
	all   map[string][]string // every element: the word heuristic and grammar seeds
	funcs map[string][]string // non-method elements: a bare Go identifier's targets
	runs  map[string]bool     // the elements a call runs
	types map[string]bool     // qualified names that are Go types

	cross   *crossIndex
	imports map[string]string // import name -> directory of the imported package
	file    string            // the file whose seeds are resolved
}

// pkgNames is the name table of one directory, split by Go package clause. A Go
// file resolves its names in its own package's table, so a package p_test file
// is a separate namespace from package p in the same directory. A file with no
// clause (another language, or a Go file the parser rejected) resolves in the
// table of every element, as a whole directory always did.
type pkgNames struct {
	all   nameTable            // every element of the directory
	byPkg map[string]nameTable // the elements of each Go package clause
}

// nameTableOf indexes the qualified names of a directory's elements by name, one
// table per Go package clause (see pkgNames). Build tags are not evaluated: two
// files of one package whose //go:build constraints exclude each other, such as
// plat_linux.go and plat_windows.go, share a namespace, so each sees the other's
// same-named function (a documented ceiling).
func nameTableOf(els []indexedElem) pkgNames {
	pn := pkgNames{all: namesOf(els), byPkg: map[string]nameTable{}}
	groups := map[string][]indexedElem{}
	for _, e := range els {
		groups[e.pkg] = append(groups[e.pkg], e)
	}
	// One pass per clause over its own elements: a directory of programs has a
	// clause a file.
	for pkg, group := range groups {
		if pkg != "" {
			pn.byPkg[pkg] = namesOf(append(group, groups[""]...))
		}
	}
	return pn
}

// namesOf is the name table of els.
func namesOf(els []indexedElem) nameTable {
	nt := nameTable{all: map[string][]string{}, funcs: map[string][]string{}, runs: map[string]bool{}, types: map[string]bool{}}
	for _, e := range els {
		nt.all[e.name] = append(nt.all[e.name], e.qn)
		if e.etype == "function" || e.etype == "method" || e.etype == "constructor" {
			nt.runs[e.qn] = true
		}
		if e.etype == "type" && e.lang == "go" {
			nt.types[e.qn] = true
		}
		if e.etype != "method" {
			nt.funcs[e.name] = append(nt.funcs[e.name], e.qn)
		}
	}
	return nt
}

// forFile returns the table of fe's package with the cross-package view of fe.
func (pn pkgNames) forFile(cx *crossIndex, fe fileElements) nameTable {
	nt, ok := pn.byPkg[fe.pkg]
	if !ok {
		nt = pn.all
	}
	return nt.forFile(cx, fe)
}

// forFile returns the table with the cross-package view of fe, the Go file the
// seeds come from.
func (nt nameTable) forFile(cx *crossIndex, fe fileElements) nameTable {
	out := nt
	out.cross = cx
	out.file = fe.rel
	out.imports = cx.importDirs(fe.imports, dirOf(fe.rel))
	return out
}

// links reports whether the file the seeds come from can mean the target.
func (nt nameTable) links(qn string) bool {
	if nt.cross == nil {
		return true
	}
	to, _, _ := strings.Cut(qn, "::")
	return nt.cross.linkable(nt.file, to)
}

// edgeSet is one file's relationship batch under construction. It holds one
// edge per (source, target, rel_type) and never a self edge. Every use line an
// edge is added with (its "line" metadata) is collected, so rels() can write
// all of them.
type edgeSet struct {
	out   []store.Relationship
	at    map[[3]string]int // edge key -> index in out
	sites [][]int           // use lines of out[i]
	cut   bool              // an edge cap dropped a link
}

func newEdgeSet() *edgeSet { return &edgeSet{at: map[[3]string]int{}} }

// add records r, or the use line it carries, and reports whether r is a new edge.
// A duplicate with a higher confidence replaces the edge, so its confidence and
// resolution are those of the strongest use; the use lines of every duplicate
// are kept.
func (s *edgeSet) add(r store.Relationship) bool {
	n := len(s.out)
	i := s.edge(r)
	if i < 0 {
		return false
	}
	if line, ok := r.Metadata["line"].(int); ok {
		s.sites[i] = append(s.sites[i], line)
	}
	return len(s.out) > n
}

// addAt is add for a use at line, without the metadata that rels writes anyway.
func (s *edgeSet) addAt(r store.Relationship, line int) {
	if i := s.edge(r); i >= 0 {
		s.sites[i] = append(s.sites[i], line)
	}
}

// edge is the index of r's edge in out, added when new; -1 for one to itself.
func (s *edgeSet) edge(r store.Relationship) int {
	if r.Source == r.Target {
		return -1
	}
	key := [3]string{r.Source, r.Target, r.RelType}
	i, seen := s.at[key]
	if !seen {
		i = len(s.out)
		s.at[key] = i
		s.out = append(s.out, r)
		s.sites = append(s.sites, nil)
	} else if r.Confidence > s.out[i].Confidence {
		s.out[i] = r
	}
	return i
}

// has reports an edge already in the batch.
func (s *edgeSet) has(src, dst, typ string) bool {
	_, ok := s.at[[3]string{src, dst, typ}]
	return ok
}

// rels returns the batch. An edge with use lines gets line = its smallest line
// and lines = every use line, sorted and de-duplicated.
func (s *edgeSet) rels() []store.Relationship {
	for i, sites := range s.sites {
		if len(sites) == 0 {
			continue
		}
		slices.Sort(sites)
		sites = slices.Compact(sites)
		if s.out[i].Metadata == nil {
			s.out[i].Metadata = map[string]any{}
		}
		m := s.out[i].Metadata
		m["line"] = sites[0]
		m["lines"] = sites
	}
	return s.out
}

// addQualifiedEdges adds a file's qualified seeds (alias.Name) as edges to the
// exported elements of the imported directory, at confidence 0.8 with the use
// line. The caps of addRelationships do not apply to them: each is an exact
// import use.
func addQualifiedEdges(set *edgeSet, quals []qualifiedSeed, names nameTable) {
	for _, q := range quals {
		dir, ok := names.imports[q.Alias]
		if !ok {
			continue
		}
		rel := "references"
		if q.Call {
			rel = "calls"
		}
		for _, tqn := range names.cross.qualifiedTargets(dir, q.Name) {
			if !names.links(tqn) {
				continue
			}
			rel := rel
			if names.cross.all[q.Name].types[tqn] {
				rel = "references"
			}
			set.add(store.Relationship{
				Source: q.Source, Target: tqn, RelType: rel, Confidence: qualifiedConf,
				Metadata: map[string]any{"line": q.Line},
			})
		}
	}
}

// fileRelationships is the whole relationship batch of one Go or other file:
// the edges of its elements plus the cross-package edges of its qualified seeds.
// names must come from forFile for a Go file. cut says an edge cap dropped a
// link of the file.
func fileRelationships(fe fileElements, names nameTable) (rels []store.Relationship, cut bool) {
	if fe.script != nil {
		return fe.rels, false // made by tsProject.link, which has no edge cap
	}
	set := newEdgeSet()
	addRelationships(set, fe.elements, names)
	addQualifiedEdges(set, fe.qualified, names)
	return set.rels(), set.cut
}

// relationships computes the relationship batch for one file's elements:
//   - contains: parent -> child, confidence 1.0;
//   - Go elements from the AST tier (seeded): each name seed resolves in the
//     element's directory. A bare identifier resolves to same-package non-method
//     elements (calls for a call site, references otherwise; confidence 0.5). An
//     x.Name method seed (called or taken as a value) resolves through the
//     receiver's static type in crossIndex.methodTargets (confidence 0.4,
//     "method-by-name"; 0.3 for "interface-dispatch" and "interface-spec"). Every
//     such edge carries its first use line as metadata {"line": N} and every
//     use line of that edge as {"lines": [...]} (sorted, de-duplicated). Qualified
//     seeds (alias.Name) make their edges in addQualifiedEdges, outside these caps;
//   - other elements: a whole-word identifier in the element's content matching
//     another element's name (confidence 0.5, self-calls dropped, one row per
//     (source, target) pair), plus the grammar-derived call seeds carried by
//     the element (confidence 0.7 — an exact call site rather than a word:
//     an objc message selector such as "log:level:" is not a word and can
//     only be resolved by the tree-sitter tier).
//
// Heuristic guards (documented ceilings — the naive "every word vs every
// name" match explodes on JS/TS corpora where thousands of short identifiers
// (`id`, `get`, `map`, `use`) collide across files: a 12 GB polyrepo produced
// ~870 edges per file, dominated by noise):
//   - targets shorter than minCallNameLen are ignored (noise class); the
//     grammar-derived seeds and the AST seeds are exempt (they are exact, not guesses);
//   - at most maxEdgesPerElement outgoing word-heuristic calls per element (AST
//     seeds are exempt from it, see the seeded branch);
//   - the word-heuristic call and reference edges of a file stop at
//     maxEdgesPerFile. The cut is checked between elements, so it stops the
//     next element, not the current one (contains edges never count; AST seeds
//     are exact and exempt from this ceiling too).
const (
	minCallNameLen     = 4
	maxEdgesPerElement = 40
	maxEdgesPerFile    = 500
)

func relationships(els []indexedElem, names nameTable) []store.Relationship {
	set := newEdgeSet()
	addRelationships(set, els, names)
	return set.rels()
}

// addRelationships adds the element edges of one file to set (see relationships).
func addRelationships(set *edgeSet, els []indexedElem, names nameTable) {
	// fileCalls counts the call and reference edges this file added. The
	// per-file ceiling reads it, so contains edges (one per child, e.g. an
	// interface's method specs) never cut the calls behind them.
	fileCalls := 0
	exact := false // the element's seeds are AST use sites
	add := func(src, dst, typ string, conf float64, meta map[string]any) bool {
		added := set.add(store.Relationship{
			Source: src, Target: dst, RelType: typ, Confidence: conf, Metadata: meta,
		})
		if added && !exact && slices.Contains(callEdgeTypes, typ) {
			fileCalls++
		}
		return added
	}

	inBody := map[string]bool{} // the words of one element's body
	for i := range els {
		e := els[i]
		if e.parent >= 0 {
			add(els[e.parent].qn, e.qn, "contains", 1.0, nil)
		}
		// The per-file ceiling guards the word heuristic only.
		exact = e.seeded
		if e.etype == "doc" {
			continue
		}
		// A file the grammar read has its calls from the parse tree, which the
		// ceiling does not count.
		if !e.seeded && !e.parsed && fileCalls >= maxEdgesPerFile {
			set.cut = true
			continue
		}
		// A type or class names what it holds (an interface's method specs,
		// a struct's fields); it never calls, so its names are references.
		callRel := "calls"
		if e.etype == "type" || e.etype == "class" {
			callRel = "references"
		}
		// Grammar-derived call sites first: they are exact (an objc selector
		// resolves to the methods that spell it, not to a word token), so they
		// do not consume the heuristic per-element edge budget below.
		linked := map[string]bool{}
		exact = e.seeded || e.parsed
		for _, c := range e.calls {
			// An objc selector is exact where another name only matches.
			conf := 0.5
			if e.lang == "objc" {
				conf = 0.7
			}
			for _, tqn := range names.all[c.name] {
				for _, line := range c.lines {
					add(e.qn, tqn, callRel, conf, map[string]any{"line": int(line)})
				}
				linked[tqn] = true
			}
		}
		exact = e.seeded
		if e.seeded {
			// AST seeds are exact use sites, so they are not counted against the
			// per-element ceiling, which guards the word heuristic. Under that
			// ceiling a large function lost its later call sites to the first
			// forty name fan-outs (index.go:556 in indexDir, main.go:628 in serve).
			for _, s := range e.seeds {
				if s.Kind == "qualified" {
					continue // cross-package: qualifiedEdges
				}
				rel := "references"
				if s.Call && callRel == "calls" {
					rel = "calls"
				}
				var targets []methodTarget
				if s.Kind == "method" {
					targets = names.cross.methodTargets(names.file, s)
				} else {
					for _, q := range names.funcs[s.Name] {
						targets = append(targets, methodTarget{qn: q, conf: 0.5})
					}
				}
				for _, t := range targets {
					if linked[t.qn] || !names.links(t.qn) {
						continue
					}
					rel := rel
					if rel == "calls" && names.types[t.qn] {
						rel = "references" // a conversion calls nothing
					}
					meta := map[string]any{"line": s.Line}
					if t.resolution != "" {
						meta["resolution"] = t.resolution
					}
					add(e.qn, t.qn, rel, t.conf, meta)
				}
			}
		} else {
			if e.parsed && fileCalls >= maxEdgesPerFile {
				set.cut = true
				continue
			}
			outgoing := 0
			// Scan the code only: the leading doc block (docLen bytes) is prose,
			// not a call site, and comments in the body are not code.
			code := e.content
			if e.docLen > 0 && e.docLen <= len(code) {
				code = code[e.docLen:]
			}
			// A comment in the body, line or block, is prose as well: a name in it is
			// no call.
			code = stripComments(code, e.lang)
			// A name used only in the declaration's signature — a parameter,
			// return or receiver type — is a reference, not a call: `Engine.Query`
			// does not call `Engine`. Names in the body (Python `Greeter()`, Go
			// `Widget{}`) stay calls. impact follows both edge types.
			sig, body := splitSignature(code)
			clear(inBody)
			for w := range words(body) {
				inBody[w] = true
			}
		words:
			for _, part := range [2]string{sig, body} {
				for w := range words(part) {
					if len(w) < minCallNameLen {
						continue // short identifiers are noise, not call sites
					}
					rel := callRel
					// The parse tree has said what a parsed element calls.
					if !inBody[w] || e.parsed {
						rel = "references"
					}
					for _, target := range names.all[w] {
						if linked[target] || target == e.qn || set.has(e.qn, target, rel) || e.parsed && names.runs[target] {
							continue // linked already, exactly or by an earlier word
						}
						if outgoing >= maxEdgesPerElement {
							set.cut = true
							break words
						}
						if add(e.qn, target, rel, 0.5, nil) {
							outgoing++
						}
					}
				}
			}
		}
	}
}

// splitSignature separates a declaration's signature (its first line up to
// the opening brace, or up to the `):` of a Python-style def) from the rest.
func splitSignature(code string) (sig, body string) {
	first, rest, _ := strings.Cut(code, "\n")
	if i := strings.Index(first, "{"); i >= 0 {
		return first[:i], first[i:] + "\n" + rest
	}
	if i := strings.Index(first, "):"); i >= 0 {
		return first[:i+2], first[i+2:] + "\n" + rest
	}
	return first, rest
}
