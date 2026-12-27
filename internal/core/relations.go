package core

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/FreePeak/LeanKG/internal/graph"
	"github.com/FreePeak/LeanKG/internal/store"
)

// Relations is the structured answer of one relation verb, for callers that
// render it themselves (the CLI's --compress). It reads the same graph the
// query envelope does.
type Relations struct {
	Seed       string      // the qualified name answered for
	Candidates []string    // set instead of an answer when the symbol names many
	Groups     []Relations // one answer per symbol, when it names a few
	Rows       []Relation  // production files first, then depth, file and line
	Total      int         // rows before the limit cut
	InTests    int         // rows of Total in test files
	Partial    bool        // a traversal budget stopped the walk
	Uncertain  int         // rows of Total with a Doubt
	Head       string      // freshness against HEAD, or the store's freshness label
	Dirty      int         // uncommitted indexable files the index does not hold
	SeedsUsed  int         // elements seeded from a file; 0 for a symbol
	Depth      int         // levels of callers walked, when more than one
	ProdOnly   bool        // the scope left test files out

	Possible      []string // "<file>:<line> | <source>" sites no edge explains, capped
	PossibleTotal int
	PossibleTests int    // sites of PossibleTotal in test files
	Unverified    bool   // unresolved sites could not be checked
	Note          string // calls that leave the repository, or callers outside it
	// What the uncommitted files hold of the asked name: lines the answer
	// lacks (at most 5 of UncommittedTotal), and rows dropped as gone.
	Uncommitted      []string
	UncommittedTotal int
	Stale            int
	Added            bool // the symbol is declared only in an uncommitted file
}

// Relation is one result: Symbol stands in Rel to the seed, at File:Lines.
type Relation struct {
	File    string
	Lines   []int    // use lines, or the definition line
	Source  []string // callers: the source of each of Lines, "" when unknown
	Symbol  string
	Rel     string
	Depth   int
	Doubt   string // why the row is not certain, "" when it is
	Changed bool   // File has uncommitted changes, so the lines may be off
}

// UnknownSymbolError reports a symbol that names no indexed element.
type UnknownSymbolError struct {
	Symbol      string
	Suggestions []string
}

func (e *UnknownSymbolError) Error() string {
	msg := "unknown symbol " + e.Symbol
	if len(e.Suggestions) > 0 {
		msg += "; did you mean " + strings.Join(e.Suggestions, ", ") + "?"
	}
	return msg
}

// IsRelationVerb reports whether Relations answers verb.
func IsRelationVerb(verb string) bool {
	return verb == "callers" || verb == "callees" || verb == "impact"
}

// qnReads answers a qualified-name lookup from the file's elements, one indexed
// read per file. FindExact scans every element of the project, and a site query
// does one lookup per caller.
type qnReads struct {
	store.ElementReader
	store.GraphReader
	files map[string][]store.Element
}

func (e *Engine) graphReads() qnReads {
	return qnReads{ElementReader: e.st, GraphReader: e.st, files: map[string][]store.Element{}}
}

func (r qnReads) FindExact(ctx context.Context, name string) ([]store.Element, error) {
	if file, _, ok := strings.Cut(name, "::"); ok {
		els, read := r.files[file]
		if !read {
			var err error
			if els, err = r.ElementsInFile(ctx, file); err != nil {
				return nil, err
			}
			r.files[file] = els
		}
		if el, ok := graph.ExactQN(els, name); ok {
			return []store.Element{el}, nil
		}
	}
	return r.ElementReader.FindExact(ctx, name)
}

// lineAt is the source at file:line, from the smallest element covering it.
func (r qnReads) lineAt(ctx context.Context, file string, line int) (string, error) {
	els, read := r.files[file]
	if !read {
		var err error
		if els, err = r.ElementsInFile(ctx, file); err != nil {
			return "", err
		}
		r.files[file] = els
	}
	var best store.Element
	for _, el := range els {
		if el.LineStart <= line && line <= el.LineEnd && el.Content != "" &&
			(best.Content == "" || el.LineEnd-el.LineStart < best.LineEnd-best.LineStart) {
			best = el
		}
	}
	return SourceLine(best, line), nil
}

// answeredCandidates is the most symbols of one name that are each answered.
const answeredCandidates = 3

// Relations answers callers, callees or impact for symbol. A symbol that names
// a few elements is answered for each, and one that names more gets the
// candidates; never their union.
// depth applies to callers (<=0 means 1) and impact (<=0 means 2); limit <=0
// means graphCallerLimit; scope is args.scope (all, code, prod).
func (e *Engine) Relations(ctx context.Context, verb, symbol string, depth, limit int, scope string) (Relations, error) {
	var out Relations
	if !IsRelationVerb(verb) {
		return out, fmt.Errorf("relations: unknown verb %q", verb)
	}
	keep, scopeName, err := graphScope(scope)
	if err != nil {
		return out, err
	}
	if verb == "callees" && depth > 1 {
		return out, errCalleeDepth
	}
	if err := e.rebuilding(ctx); err != nil {
		return out, err
	}
	out.ProdOnly = scopeName != ScopeAll
	// git status takes about as long as the rest of the answer: run it beside.
	dirty := make(chan []string, 1)
	go func() { dirty <- e.changedFiles(ctx) }()

	reads := e.graphReads()
	switch {
	case depth > graph.MaxDepth:
		depth = graph.MaxDepth
	case depth <= 0 && verb == "impact":
		depth = graph.DefaultDepth
	case depth <= 0:
		depth = 1
	}
	if verb == "callers" && depth > 1 {
		out.Depth = depth
	}
	var file string
	var fileSet []string
	if verb == "impact" {
		if file, fileSet, err = e.fileSeeds(ctx, symbol); err != nil {
			return out, err
		}
	}
	var rows []Relation
	var missed unresolvedSites
	if file != "" {
		out.Seed, out.SeedsUsed = file, len(fileSet)
		if rows, missed, out.Partial, err = e.impactRows(ctx, reads, fileSet, depth, keep); err != nil {
			return out, err
		}
	} else {
		seeds, err := e.relationSeeds(ctx, symbol)
		if err != nil {
			return out, err
		}
		if len(seeds) > answeredCandidates {
			out.Candidates = seeds
			return out, nil
		}
		if len(seeds) > 1 {
			for _, qn := range seeds {
				one, err := e.Relations(ctx, verb, qn, depth, limit, scope)
				if err != nil {
					return out, err
				}
				out.Groups = append(out.Groups, one)
			}
			return out, nil
		}
		out.Seed = seeds[0]
		known, err := graph.Known(ctx, reads, out.Seed)
		if err != nil {
			return out, err
		}
		if !known {
			if verb != "callees" {
				p := e.pendingFor(ctx, <-dirty, symbol)
				if file := p.declares(symbol); file != "" {
					out.Seed, out.Added = file+"::"+bareName(symbol), true
					out.Uncommitted, out.UncommittedTotal = p.missing(nil, keep)
					return out, nil
				}
			}
			if verb == "impact" && e.looksLikeFile(symbol) {
				return out, fmt.Errorf("%w: %s", errFileNotIndexed, symbol)
			}
			names, err := e.didYouMean(ctx, symbol)
			if err != nil {
				return out, err
			}
			return out, &UnknownSymbolError{Symbol: symbol, Suggestions: names}
		}
		seed, _, err := elementByQN(ctx, reads, out.Seed)
		if err != nil {
			return out, err
		}
		switch verb {
		case "impact":
			rows, missed, out.Partial, err = e.impactRows(ctx, reads, []string{out.Seed}, depth, keep)
		case "callers":
			if rows, out.Partial, err = e.siteRows(ctx, reads, seed, out.Seed, true); err == nil {
				rows = slices.DeleteFunc(rows, func(r Relation) bool { return !keep(r.File) })
				more, expanded, cut, ferr := e.furtherCallers(ctx, reads, []string{out.Seed}, rows, depth, keep)
				if ferr != nil {
					return out, ferr
				}
				rows, out.Partial = append(rows, more...), out.Partial || cut
				var walk []string
				if walk, _, _, err = e.walkSites(ctx, append([]string{out.Seed}, expanded...), true, ""); err == nil {
					missed, err = e.possibleCallers(ctx, walk, keep)
				}
			}
		default:
			if rows, out.Partial, err = e.siteRows(ctx, reads, seed, out.Seed, false); err == nil {
				missed, err = e.possibleCallees(ctx, out.Seed)
			}
		}
		if err != nil {
			return out, err
		}
	}
	rows = slices.DeleteFunc(rows, func(r Relation) bool { return !keep(r.File) })
	out.Possible, out.PossibleTotal, out.Unverified = missed.lines(), missed.Total, missed.Unverified
	out.PossibleTests = missed.InTests
	out.Note = missed.Note
	if verb != "callees" && file == "" {
		if out.Note, err = e.outsideNote(ctx, reads, out.Seed); err != nil {
			return out, err
		}
	}
	if missed.Unsearched != "" {
		out.Note = strings.TrimPrefix(out.Note+"\n"+missed.Unsearched, "\n")
	}

	changed := <-dirty
	var p pending
	if verb != "callees" && file == "" {
		p = e.pendingFor(ctx, changed, out.Seed)
		if rows, out.Stale, err = dropStale(ctx, reads, p, verb, rows); err != nil {
			return out, err
		}
		have := map[string]bool{}
		for _, row := range rows {
			for _, line := range row.Lines {
				have[row.File+":"+strconv.Itoa(line)] = true
			}
		}
		for _, site := range missed.Sites {
			have[site] = true
		}
		if verb == "impact" && len(p.lines) > 0 {
			if err := e.callLines(ctx, p, out.Seed, have); err != nil {
				return out, err
			}
		}
		out.Uncommitted, out.UncommittedTotal = p.missing(have, keep)
		changed = nil // said by the lines above, or not at all
	} else if _, ok := slices.BinarySearch(changed, fileOfQN(out.Seed)); !ok && file == "" {
		changed = nil
	}
	slices.SortFunc(rows, func(a, b Relation) int {
		return cmp.Or(
			boolCompare(isTestPath(a.File), isTestPath(b.File)),
			cmp.Compare(a.Depth, b.Depth),
			boolCompare(a.Rel != relImplements, b.Rel != relImplements),
			cmp.Compare(a.File, b.File),
			slices.Compare(a.Lines, b.Lines),
			cmp.Compare(a.Symbol, b.Symbol),
		)
	})
	for i := range rows {
		_, rows[i].Changed = slices.BinarySearch(changed, rows[i].File)
		if isTestPath(rows[i].File) {
			out.InTests++
		}
		if rows[i].Doubt != "" {
			out.Uncertain++
		}
	}
	out.Total, out.Dirty = len(rows), len(changed)
	if limit <= 0 {
		limit = graphCallerLimit
	}
	out.Rows = rows[:min(len(rows), limit)]
	if verb == "callers" {
		for i, r := range out.Rows {
			if r.Source != nil {
				continue // already read from the working folder
			}
			for _, line := range r.Lines {
				src, err := reads.lineAt(ctx, r.File, line)
				if err != nil {
					return out, err
				}
				out.Rows[i].Source = append(out.Rows[i].Source, src)
			}
		}
	}
	if out.Head = store.HeadSync(ctx, e.st); out.Head == store.HeadSyncUnknown {
		els, err := e.st.ElementPresence(ctx)
		if err != nil {
			return out, err
		}
		out.Head = e.freshness(ctx, els)
	}
	return out, nil
}

// dropStale brings the direct rows up to the changed files: a caller row's lines
// move with the edit and are dropped when the call is gone; an impact row is
// dropped when its file lost the name.
func dropStale(ctx context.Context, reads qnReads, p pending, verb string, rows []Relation) ([]Relation, int, error) {
	stale, kept := 0, rows[:0]
	for _, r := range rows {
		switch {
		case r.Depth != 1 || r.Rel == relImplements || !p.edited(r.File):
		case verb != "callers":
			if p.stale(r.File) {
				stale++
				continue
			}
		case len(r.Lines) > 0:
			var lines []int
			var source []string
			for _, line := range r.Lines {
				old, err := reads.lineAt(ctx, r.File, line)
				if err != nil {
					return nil, 0, err
				}
				at, text, ok := p.now(r.File, line, old)
				switch {
				case !ok:
					stale++
				case !slices.Contains(lines, at):
					lines, source = append(lines, at), append(source, text)
				}
			}
			if len(lines) == 0 {
				continue
			}
			r.Lines, r.Source = lines, source
		}
		kept = append(kept, r)
	}
	return kept, stale, nil
}

const relImplements = "implements"

var errCalleeDepth = errors.New("callees lists direct calls only: depth applies to callers and impact")

// furtherCallers is the callers of level1's callers, levels 2 to depth, each
// once at its smallest level; a caller reached only through a doubtful one is
// doubtful. expanded is every symbol whose callers were read, and keep drops
// the files the scope leaves out.
func (e *Engine) furtherCallers(ctx context.Context, reads qnReads, seeds []string, level1 []Relation, depth int, keep func(string) bool) (more []Relation, expanded []string, truncated bool, err error) {
	seen := map[string]bool{}
	for _, s := range seeds {
		seen[s] = true
	}
	for _, r := range level1 {
		seen[r.Symbol] = true
	}
	frontier := level1
	for d := 2; d <= depth && len(frontier) > 0; d++ {
		var next []Relation
		at, asked := map[string]int{}, map[string]bool{}
		for _, via := range frontier {
			if via.Rel == relImplements || asked[via.Symbol] {
				continue
			}
			asked[via.Symbol] = true
			if len(seen) > graph.NodeBudget {
				return append(more, next...), expanded, true, nil
			}
			el, ok, err := elementByQN(ctx, reads, via.Symbol)
			if err != nil {
				return nil, nil, false, err
			}
			if !ok {
				continue
			}
			expanded = append(expanded, via.Symbol)
			rows, cut, err := e.siteRows(ctx, reads, el, via.Symbol, true)
			if err != nil {
				return nil, nil, false, err
			}
			truncated = truncated || cut
			for _, r := range rows {
				if r.Rel == relImplements || !keep(r.File) {
					continue
				}
				r.Depth, r.Doubt = d, cmp.Or(r.Doubt, via.Doubt)
				if i, ok := at[r.Symbol]; ok {
					next[i].Lines = slices.Compact(slices.Sorted(slices.Values(append(next[i].Lines, r.Lines...))))
					if prefer(r.Rel, r.Doubt, next[i]) {
						next[i].Rel, next[i].Doubt = r.Rel, r.Doubt
					}
				} else if !seen[r.Symbol] {
					seen[r.Symbol], at[r.Symbol] = true, len(next)
					next = append(next, r)
				}
			}
		}
		more, frontier = append(more, next...), next
	}
	return more, expanded, truncated, nil
}

// prefer reports whether row gives way to an edge of type rel: a certain edge
// over a doubtful one, and between equals a call, so that an answer does not
// depend on the order its edges come in.
func prefer(rel, doubt string, row Relation) bool {
	switch {
	case row.Rel == "":
		return true
	case (doubt == "") != (row.Doubt == ""):
		return doubt == ""
	}
	return rel == "calls"
}

func boolCompare(a, b bool) int {
	switch {
	case a == b:
		return 0
	case b:
		return -1
	}
	return 1
}

// relationSeeds is the elements symbol names: one, or the candidates to pick
// from. A bare name shared by types as well as callables is ambiguous too.
func (e *Engine) relationSeeds(ctx context.Context, symbol string) ([]string, error) {
	symbol = strings.TrimSpace(symbol)
	if !strings.ContainsAny(symbol, "./:") {
		els, err := e.st.FindExact(ctx, symbol)
		if err != nil {
			return nil, err
		}
		if _, ok := graph.ExactQN(els, symbol); ok {
			return []string{symbol}, nil
		}
		var named []string
		for _, el := range els {
			if el.Name == symbol && aliasElementTypes[el.ElementType] {
				named = append(named, el.QualifiedName)
			}
		}
		if len(named) > 0 {
			slices.SortFunc(named, func(a, b string) int {
				return cmp.Or(boolCompare(isTestPath(fileOfQN(a)), isTestPath(fileOfQN(b))), cmp.Compare(a, b))
			})
			return named, nil
		}
	}
	seeds, _, _, err := e.resolveGraphSeeds(ctx, symbol)
	return seeds, err
}

func fileOfQN(qn string) string {
	file, _, _ := strings.Cut(qn, "::")
	return file
}

// siteRows is the callers or callees of seed: one row per caller with its use
// lines, or per callee at its definition.
func (e *Engine) siteRows(ctx context.Context, reads qnReads, seed store.Element, qn string, incoming bool) ([]Relation, bool, error) {
	walk, bySeed, truncated, err := e.walkSites(ctx, []string{qn}, incoming, "")
	if err != nil {
		return nil, false, err
	}
	spec := graph.IsInterfaceSpec(seed)
	// One entry per use: a certain edge wins over a doubtful one.
	type use struct {
		qn   string
		line int
	}
	best := map[use]graph.Site{}
	rel := map[use]Relation{}
	for _, s := range walk {
		for _, site := range bySeed[s] {
			r := Relation{Rel: site.RelType, Depth: 1}
			static := spec && s == qn
			if !incoming {
				el, ok, err := elementByQN(ctx, reads, site.QN)
				if err != nil {
					return nil, false, err
				}
				static = ok && graph.IsInterfaceSpec(el)
			}
			r.Doubt = siteDoubt(site.File, site.Confidence, static)
			// A direct call of an implementation is not a call of the interface.
			if spec && incoming && s != qn && r.Doubt == "" {
				r.Rel = "calls-impl"
			}
			k := use{site.QN, site.Line}
			if !incoming {
				k.line = 0 // a callee is listed once, whatever it is called from
			}
			old, seen := rel[k]
			if seen && (old.Doubt == "" && (r.Doubt != "" || old.Rel != "calls-impl")) {
				continue
			}
			best[k], rel[k] = site, r
		}
	}
	type group struct{ qn, rel, doubt string }
	rows := map[group]*Relation{}
	for k, r := range rel {
		g := group{k.qn, r.Rel, r.Doubt}
		row := rows[g]
		if row == nil {
			r.File, r.Symbol = best[k].File, k.qn
			// The definition: the callee's place, and the fallback for a
			// caller whose edge carries no use line.
			if !incoming || k.line == 0 {
				el, ok, err := elementByQN(ctx, reads, k.qn)
				if err != nil {
					return nil, false, err
				}
				if !incoming {
					r.File = fileOfQN(k.qn)
				}
				if ok {
					r.File, r.Lines = el.FilePath, []int{el.LineStart}
				}
			}
			row = &r
			rows[g] = row
		}
		if incoming && k.line > 0 {
			row.Lines = append(row.Lines, k.line)
		}
	}
	out := make([]Relation, 0, len(rows))
	for _, r := range rows {
		slices.Sort(r.Lines)
		r.Lines = slices.Compact(r.Lines)
		out = append(out, *r)
	}
	if incoming {
		impls, loose, err := e.implementers(ctx, seed)
		if err != nil {
			return nil, false, err
		}
		for _, m := range impls {
			r := Relation{File: m.FilePath, Lines: []int{m.LineStart}, Symbol: m.QualifiedName, Rel: relImplements, Depth: 1}
			if loose {
				r.Doubt = doubtName
			}
			out = append(out, r)
		}
	}
	return out, truncated, nil
}

// impactRows is the dependents of the seeds, each with the edge it was reached
// through, and the unresolved sites that could add more. A row reached only
// through a doubtful edge is doubtful.
func (e *Engine) impactRows(ctx context.Context, reads qnReads, seeds []string, depth int, keep func(string) bool) ([]Relation, unresolvedSites, bool, error) {
	var missed unresolvedSites
	hits, bounds, err := e.walkImpact(ctx, reads, seeds, depth)
	if err != nil {
		return nil, missed, false, err
	}
	if missed, err = e.impactPossible(ctx, hits, bounds.Depth, keep); err != nil {
		return nil, missed, false, err
	}
	at := map[string]int{}
	for _, h := range hits {
		at[h.QN] = h.Depth
	}
	doubt := map[string]string{}
	var out []Relation
	// graph.Impact lists the hits level by level, so a parent's doubt is known.
	for _, h := range hits {
		if h.Depth == 0 {
			continue
		}
		el, found, err := elementByQN(ctx, reads, h.QN)
		if err != nil {
			return nil, missed, false, err
		}
		r := Relation{Symbol: h.QN, File: fileOfQN(h.QN), Depth: h.Depth}
		if found {
			r.File, r.Lines = el.FilePath, []int{el.LineStart}
		}
		edges, err := reads.Outgoing(ctx, h.QN)
		if err != nil {
			return nil, missed, false, err
		}
		for _, edge := range edges {
			if d, ok := at[edge.Target]; !ok || d != h.Depth-1 {
				continue
			}
			target, ok, err := elementByQN(ctx, reads, edge.Target)
			if err != nil {
				return nil, missed, false, err
			}
			why := siteDoubt(r.File, edge.Confidence, ok && graph.IsInterfaceSpec(target))
			if edge.RelType == "contains" {
				why = ""
			}
			why = cmp.Or(why, doubt[edge.Target])
			if prefer(edge.RelType, why, r) {
				r.Rel, r.Doubt = edge.RelType, why
			}
		}
		doubt[h.QN] = r.Doubt
		out = append(out, r)
	}
	return out, missed, bounds.Truncated, nil
}

// Knows reports whether symbol names something Relations can answer for: an
// element, or an indexed file.
func (e *Engine) Knows(ctx context.Context, symbol string) (bool, error) {
	if file, _, err := e.fileSeeds(ctx, symbol); err != nil || file != "" {
		return file != "", err
	}
	seeds, err := e.relationSeeds(ctx, symbol)
	if err != nil || len(seeds) == 0 {
		return false, err
	}
	return graph.Known(ctx, e.graphReads(), seeds[0])
}
