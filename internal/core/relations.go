package core

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/FreePeak/LeanKG/internal/graph"
	"github.com/FreePeak/LeanKG/internal/store"
)

// Relations is the structured answer of one relation verb, for callers that
// render it themselves (the CLI's --compress). It reads the same graph the
// query envelope does.
type Relations struct {
	Seed       string      // the qualified name answered for
	Declared   string      // of a field: where it is declared, said first
	Asked      string      // the name asked for, set when no symbol is spelled so
	Candidates []string    // set instead of an answer when the symbol names many
	Groups     []Relations // one answer per symbol, when it names a few
	Rows       []Relation  // production files first, then depth, file and line
	Total      int         // rows before the limit cut
	LineTotal  int         // lines of those rows: the unit the limit counts
	Cut        bool        // rows or lines were left out
	InTests    int         // rows of Total in test files
	Partial    bool        // a traversal budget stopped the walk
	WholeDepth int         // of a stopped impact walk: the depth that is whole
	Uncertain  int         // rows of Total with a Doubt
	Head       string      // freshness against HEAD, or the store's freshness label
	Dirty      int         // uncommitted indexable files the index does not hold
	Unchecked  string      // why git could not say what is uncommitted
	SeedsUsed  int         // elements seeded from a file; 0 for a symbol
	Depth      int         // levels of callers walked, when more than one
	ProdOnly   bool        // the scope left test files out

	Possible      []string // "<file>:<line> | <source>" sites no edge explains, to the limit
	PossibleTotal int
	PossibleTests int // sites of PossibleTotal in test files
	PossibleFar   int // sites of PossibleTotal near no asked symbol
	// unread is set when the sources hold a name in more files than were read:
	// the possible sites are those of the files read, so the answer is not
	// complete.
	unread     *unreadFiles
	Unverified bool // unresolved sites could not be checked
	// PossibleAtLeast says PossibleTotal is a lower bound; Partial says the
	// same of Total.
	PossibleAtLeast bool
	Every           bool // every type implements the seed, so none is listed
	heirs           bool // the implementers are of a TypeScript head (scriptHeirs)
	// Of Implementers, those the index cannot tell.
	ImplementersUnsure int
	Note               string // calls that leave the repository, or callers outside it
	ByFramework        bool   // a framework calls the seed: no row is not "no caller"
	Implementers       int    // impact of a Go interface: the implementers no row holds
	// What the uncommitted files hold of the asked name: lines the answer
	// lacks (at most 5 of UncommittedTotal), and rows dropped as gone.
	Uncommitted      []string
	UncommittedTotal int
	Stale            int
	Added            bool // the symbol is declared only in an uncommitted file
	// SelfCalls is where the seed calls itself, as "file:line": no row and no
	// total holds it, and a change of its signature has to change it too.
	SelfCalls []string

	// Set by the compact renderer when its budget, not the limit, drops rows:
	// what the whole answer takes, the rows listed before that and whether the
	// limit had cut already.
	fullBytes, listed int
	limited           bool
	// possibleListed is the sites listed before the budget dropped some, far
	// those that are near no asked symbol, possibleBytes what all of them take
	// at most and needBytes what the whole answer then does.
	possibleListed, possibleBytes, needBytes int
	// listAll: the question asked for a limit that lists every possible site.
	listAll bool
	leftOut []Relation // rows the token budget dropped
	far     map[string]bool
	// doubt is why each symbol that no certain row names is doubtful, over all
	// rows, listed or not.
	doubt   map[string]string
	relType string // args.rel_type, the sites asked for

	// possibleIn is, by "<file>:<line>" of a possible site, the declaration its
	// line is in.
	possibleIn map[string]string
}

// UnreadFiles is how many other files may hold the name and were not read, 0
// when all that may were.
func (res Relations) UnreadFiles() (n int) {
	for _, g := range append([]Relations{res}, res.Groups...) {
		if g.unread != nil {
			n = max(n, g.unread.count)
		}
	}
	return n
}

// Relation is one result: Symbol stands in Rel to the seed, at File:Lines.
type Relation struct {
	File    string
	Lines   []int    // use lines, or the definition line
	Source  []string // callers: the source of each of Lines, "" when unknown
	Symbol  string
	Rel     string
	At      []int // callees: the lines of the seed that call Symbol
	Depth   int
	Doubt   string // why the row is not certain, "" when it is
	Changed bool   // File has uncommitted changes, so the lines may be off
	// build is what File asks of a Go build (index.Constraint); built says it
	// is set, so File is not read for it.
	build string
	built bool
	// holder is the module's variable around a "(module)" row, which the text
	// answer lists the row under.
	holder string
	added  []int // the indexes of Source that unheldLines filled
	uncut  []int // the lines before limitLines cut them, nil when it did not
}

// UnknownSymbolError reports a symbol that names no indexed element.
type UnknownSymbolError struct {
	Symbol      string
	Suggestions []string
	said        string // what there is of the name, when the lookup knows
}

func (e *UnknownSymbolError) Error() string {
	msg := "unknown symbol " + e.Symbol
	if len(e.Suggestions) > 0 {
		msg += "; did you mean " + strings.Join(e.Suggestions, ", ") + "?"
	}
	return msg
}

// verbImplementers lists the implements rows of callers on their own, the
// question as agents ask it.
const verbImplementers = "implementers"

// CanonicalAction is the action a query name stands for: "implements" is
// implementers.
func CanonicalAction(action string) string {
	if action == relImplements {
		return verbImplementers
	}
	return action
}

// IsRelationVerb reports whether Relations answers verb.
func IsRelationVerb(verb string) bool {
	return verb == "callers" || verb == "callees" || verb == "impact" || verb == verbImplementers
}

// qnReads answers a qualified-name lookup from the file's elements, one indexed
// read per file. FindExact scans every element of the project, and a site query
// does one lookup per caller. A lookup reads names and places only; the source
// text of a file is read for the lines an answer shows (withText).
type qnReads struct {
	store.ElementReader
	store.GraphReader
	heads, texts map[string][]store.Element
}

// headReader is a store that reads elements without their content.
type headReader interface {
	ElementHeadsInFile(ctx context.Context, path string) ([]store.Element, error)
	ElementHeadsNamed(ctx context.Context, name string) ([]store.Element, error)
}

func (e *Engine) graphReads() qnReads {
	return qnReads{ElementReader: e.st, GraphReader: e.st,
		heads: map[string][]store.Element{}, texts: map[string][]store.Element{}}
}

// inFile is read once per file and kept in cache.
func inFile(ctx context.Context, cache map[string][]store.Element, file string,
	read func(context.Context, string) ([]store.Element, error)) ([]store.Element, error) {
	els, ok := cache[file]
	if !ok {
		var err error
		if els, err = read(ctx, file); err != nil {
			return nil, err
		}
		cache[file] = els
	}
	return els, nil
}

// withText is the elements of one file with their content.
func (r qnReads) withText(ctx context.Context, file string) ([]store.Element, error) {
	return inFile(ctx, r.texts, file, r.ElementsInFile)
}

func (r qnReads) FindExact(ctx context.Context, name string) ([]store.Element, error) {
	inOneFile, named := r.ElementsInFile, r.ElementReader.FindExact
	if heads, ok := r.ElementReader.(headReader); ok {
		inOneFile, named = heads.ElementHeadsInFile, heads.ElementHeadsNamed
	}
	if file, _, ok := strings.Cut(name, "::"); ok {
		els, err := inFile(ctx, r.heads, file, inOneFile)
		if err != nil {
			return nil, err
		}
		if el, ok := graph.ExactQN(els, name); ok {
			return []store.Element{el}, nil
		}
	}
	return named(ctx, name)
}

// lineAt is the source at file:line, from the smallest element covering it.
func (r qnReads) lineAt(ctx context.Context, file string, line int) (string, error) {
	els, err := r.withText(ctx, file)
	if err != nil {
		return "", err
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

// otherSpelling reports that none of qns holds asked in its own spelling: the
// name lookup folds case, so the answer is for a symbol nobody named.
func otherSpelling(asked string, qns []string) bool {
	parts := func(s string) []string {
		return strings.FieldsFunc(s, func(r rune) bool { return strings.ContainsRune("./: ()*", r) })
	}
	return len(qns) > 0 && !slices.ContainsFunc(qns, func(qn string) bool {
		held := parts(qn)
		return !slices.ContainsFunc(parts(asked), func(p string) bool { return !slices.Contains(held, p) })
	})
}

// spellingNote says which symbol a name of another spelling was answered for.
func spellingNote(asked, answered string) string {
	return "no symbol is spelled " + asked + ": answered for " + answered
}

// answeredCandidates is the most symbols of one name that are each answered.
const answeredCandidates = 3

// Relations answers callers, callees or impact for symbol. A symbol that names
// a few elements is answered for each, and one that names more gets the
// candidates; never their union.
// depth applies to callers (<=0 means 1) and impact (<=0 means 2); limit counts
// the lines listed, <=0 meaning graphSiteLimit for callers and callees, as the
// JSON answer lists, and graphCallerLimit for impact; scope is args.scope (all,
// code, prod); relType is args.rel_type, read by callers and callees.
func (e *Engine) Relations(ctx context.Context, verb, symbol string, depth, limit int, scope string, relType ...string) (Relations, error) {
	var out Relations
	if !IsRelationVerb(verb) {
		return out, fmt.Errorf("relations: unknown verb %q", verb)
	}
	keep, scopeName, err := graphScope(scope)
	if err != nil {
		return out, err
	}
	if err := needSymbol(verb, symbol); err != nil {
		return out, err
	}
	if verb == "callees" && depth > 1 {
		return out, errCalleeDepth
	}
	rel := strings.Join(relType, "")
	if err := checkRelType(rel); err != nil {
		return out, err
	}
	if err := e.rebuilding(ctx); err != nil {
		return out, err
	}
	out.ProdOnly = scopeName != ScopeAll
	// git status takes about as long as the rest of the answer: run it beside.
	checked := make(chan treeState, 1)
	go func() {
		if e.onGit != nil {
			e.onGit()
		}
		checked <- e.worktreeState(ctx)
	}()
	tree := sync.OnceValue(func() treeState { return <-checked })

	out.relType = rel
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
	ask := question{verb: verb, rel: rel, depth: depth, limit: limit, keep: keep, dirty: func() []string { return tree().files }}
	var file string
	var fileSet []string
	if verb == "impact" {
		if file, fileSet, err = e.fileSeeds(ctx, symbol); err != nil {
			return out, err
		}
	}
	var walks []*seedWalk
	var seeds []string
	if file != "" {
		w := &seedWalk{out: out, file: file}
		w.out.Seed, w.out.SeedsUsed = file, len(fileSet)
		var bounds graph.Bounds
		w.rows, w.sought, bounds, err = e.impactRows(ctx, reads, fileSet, depth, limit, keep)
		w.out.Partial, w.out.WholeDepth = bounds.Truncated, bounds.Whole
		if err != nil {
			return out, err
		}
		walks = []*seedWalk{w}
	} else {
		seeds, err = e.relationSeeds(ctx, symbol)
		// A struct field is no symbol: a name no symbol is spelled may be one.
		var unknown *UnknownSymbolError
		if verb == "callers" && (errors.As(err, &unknown) || err == nil && len(seeds) == 1) {
			known, kerr := false, error(nil)
			if err == nil {
				known, kerr = graph.Known(ctx, reads, seeds[0])
			}
			if kerr != nil {
				return out, kerr
			}
			if !known || otherSpelling(symbol, seeds) {
				out.Asked = ""
				if walks, kerr = e.goFieldWalk(ctx, out, symbol, keep, tree().files); kerr != nil {
					return out, kerr
				}
				if walks != nil {
					return e.fieldAnswer(ctx, reads, ask, tree(), walks)
				}
			}
		}
		if err != nil {
			return out, err
		}
		if otherSpelling(symbol, seeds) {
			out.Asked = symbol
		}
		if len(seeds) > answeredCandidates {
			out.Candidates, out.Dirty, out.Unchecked = seeds, len(ask.dirty()), tree().unchecked
			out.Head, err = e.headState(ctx)
			return out, err
		}
		// Several symbols of the name are each walked here, and then the
		// sources are read once for all of them.
		asked := []string{symbol}
		if len(seeds) > 1 {
			asked = seeds
		}
		for i, name := range asked {
			one := out
			one.Asked = ""
			seed := seeds[i]
			w, err := e.walkSeed(ctx, reads, ask, one, name, seed)
			if err != nil {
				return out, err
			}
			walks = append(walks, w)
		}
	}
	if err := e.searchSites(ctx, keep, walks); err != nil {
		return out, err
	}
	head := ""
	for _, w := range walks {
		if !w.done {
			if err := e.finishWalk(ctx, reads, ask, w); err != nil {
				return w.out, err
			}
		}
		if head == "" {
			if head, err = e.headState(ctx); err != nil {
				return w.out, err
			}
		}
		if !w.done {
			w.out.Head = head
		}
		w.out.Asked, w.out.Unchecked = out.Asked, tree().unchecked
	}
	if len(walks) == 1 {
		return walks[0].out, nil
	}
	for _, w := range walks {
		out.Groups = append(out.Groups, w.out)
	}
	return out, nil
}

// fieldAnswer finishes the walks of a field. Their places are read from the
// working folder, so no uncommitted change is left to lay over them.
func (e *Engine) fieldAnswer(ctx context.Context, reads qnReads, ask question, tree treeState, walks []*seedWalk) (out Relations, err error) {
	ask.dirty = func() []string { return nil }
	head, err := e.headState(ctx)
	if err != nil {
		return out, err
	}
	for _, w := range walks {
		if !w.done {
			if err := e.finishWalk(ctx, reads, ask, w); err != nil {
				return out, err
			}
		}
		w.out.Head, w.out.Unchecked = head, tree.unchecked
		if len(walks) == 1 {
			return w.out, nil
		}
		out.Groups = append(out.Groups, w.out)
	}
	return out, nil
}

// question is what one relation query asks of every symbol it answers for.
type question struct {
	verb, rel    string
	depth, limit int
	keep         func(string) bool
	dirty        func() []string // the uncommitted files, asked of git once
}

// seedWalk is what the graph holds of one question, and what is still to be
// looked for in the sources.
type seedWalk struct {
	out    Relations
	file   string // set when the question is about a file
	rows   []Relation
	missed unresolvedSites
	sought *sought // nil: missed is whole
	done   bool    // out is the answer as it is
}

// sought is the possible sites a walk asks of the sources: those that may use
// targets, near ones of asked first. then adds what the walk knows of them.
type sought struct {
	targets, asked []string // asked is targets when nil
	deep           bool     // callers with a depth, which goes on from what uses a target
	then           func(*unresolvedSites)
}

// searchSites finds the possible sites of the walks. The script files are read
// once for all of them.
func (e *Engine) searchSites(ctx context.Context, keep func(string) bool, walks []*seedWalk) (err error) {
	var scripts []*seedWalk
	var sets []*sought
	for _, w := range walks {
		switch {
		case w.sought == nil:
		case scriptTargets(w.sought.targets):
			scripts, sets = append(scripts, w), append(sets, w.sought)
		default:
			if w.missed, err = e.findCallers(ctx, w.sought, keep); err != nil {
				return err
			}
		}
	}
	if len(scripts) > 0 {
		found, err := e.scriptCallers(ctx, keep, sets...)
		if err != nil {
			return err
		}
		for i, w := range scripts {
			w.missed = found[i]
		}
	}
	for _, w := range walks {
		if w.sought != nil {
			if err := e.orderSites(ctx, &w.missed, w.sought); err != nil {
				return err
			}
		}
	}
	return nil
}

// walkSeed reads from the graph the answer for one symbol, asked for as symbol.
func (e *Engine) walkSeed(ctx context.Context, reads qnReads, ask question, out Relations, symbol, qn string) (*seedWalk, error) {
	verb, depth, limit, keep, rel := ask.verb, ask.depth, ask.limit, ask.keep, ask.rel
	out.Seed = qn
	w := &seedWalk{}
	known, err := graph.Known(ctx, reads, out.Seed)
	if err != nil {
		return nil, err
	}
	if !known {
		if verb != "callees" {
			p := e.pendingFor(ctx, ask.dirty(), symbol)
			if file := p.declares(symbol); file != "" {
				out.Seed, out.Added = file+"::"+bareName(symbol), true
				out.Uncommitted, out.UncommittedTotal = p.missing(nil, keep)
				w.out, w.done = out, true
				return w, nil
			}
		}
		if verb == "impact" && e.looksLikeFile(symbol) {
			return nil, fmt.Errorf("%w: %s", ErrFileNotIndexed, symbol)
		}
		names, err := e.didYouMean(ctx, symbol)
		if err != nil {
			return nil, err
		}
		return nil, &UnknownSymbolError{Symbol: symbol, Suggestions: names}
	}
	seed, _, err := elementByQN(ctx, reads, out.Seed)
	if err != nil {
		return nil, err
	}
	switch verb {
	case verbImplementers:
		if out.heirs = e.isScriptHead(seed); out.heirs {
			if w.rows, w.missed, err = e.scriptHeirs(ctx, reads, seed, ask.dirty(), keep); err == nil && seed.ElementType != "class" {
				w.missed.Note = strings.Trim(structuralNote+"\n"+w.missed.Note, "\n")
			}
			break
		}
		var impls goImplementers
		if w.rows, impls, out.Partial, err = e.implementerRows(ctx, reads, seed, out.Seed); err == nil {
			out.Every = impls.every
			w.missed.Note, w.missed.Unverified, err = e.implementersNote(ctx, reads, seed, impls)
		}
	case "impact":
		var impls goImplementers
		if impls, err = e.implementers(ctx, seed); err != nil {
			return nil, err
		}
		// Those of a TypeScript type are impact rows: their edges are walked.
		if !isScriptType(seed) {
			out.Implementers, out.ImplementersUnsure = len(impls.list), len(impls.unsure)
		}
		var bounds graph.Bounds
		w.rows, w.sought, bounds, err = e.impactRows(ctx, reads, []string{out.Seed}, depth, limit, keep)
		out.Partial, out.WholeDepth = bounds.Truncated, bounds.Whole
		if err == nil {
			then := w.sought.then
			w.sought.then = func(u *unresolvedSites) {
				then(u)
				u.Unverified = u.Unverified || impls.open
			}
		}
	case "callers":
		var impls goImplementers
		if w.rows, impls, out.Partial, err = e.siteRows(ctx, reads, seed, out.Seed, true, rel); err == nil {
			w.rows = slices.DeleteFunc(w.rows, func(r Relation) bool { return !keep(r.File) })
			more, expanded, cut, ferr := e.furtherCallers(ctx, reads, []string{out.Seed}, w.rows, depth, keep)
			if ferr != nil {
				return nil, ferr
			}
			w.rows, out.Partial = oneRowPerClause(append(w.rows, more...)), out.Partial || cut
			var walk []string
			if walk, _, _, err = e.walkSites(ctx, append([]string{out.Seed}, expanded...), true, ""); err == nil {
				// A doubtful implementer is not a verified answer.
				lost := &notRead{}
				w.sought = &sought{targets: walk, deep: depth > 1, then: func(u *unresolvedSites) {
					u.Unverified = u.Unverified || impls.unverified()
					u.notChecked(lost.note())
				}}
				out.SelfCalls, err = e.selfCallSites(ctx, reads, []string{out.Seed}, lost)
			}
		}
	default:
		if w.rows, _, out.Partial, err = e.siteRows(ctx, reads, seed, out.Seed, false, rel); err == nil {
			w.missed, err = e.possibleCallees(ctx, out.Seed)
		}
	}
	w.out = out
	return w, err
}

// finishWalk joins the rows of a walk and its possible sites into its answer.
func (e *Engine) finishWalk(ctx context.Context, reads qnReads, ask question, w *seedWalk) (err error) {
	verb, limit, keep, file, dirty := ask.verb, ask.limit, ask.keep, w.file, ask.dirty
	out, rows, missed := &w.out, w.rows, w.missed
	rows = slices.DeleteFunc(rows, func(r Relation) bool { return !keep(r.File) })
	out.PossibleTotal = missed.Total
	out.PossibleFar, out.far = len(missed.far), missed.far
	out.unread = missed.Unread
	for _, site := range missed.Sites {
		out.possibleBytes += len(site) + len(" possible | \n") + sourceWidth + len("...")
	}
	out.PossibleTests, out.PossibleAtLeast = missed.InTests, missed.AtLeast
	out.Note = missed.Note
	// Only callers and impact are questions about uses of the name.
	uses := verb == "callers" || verb == "impact"
	if uses && file == "" {
		if out.Note, out.ByFramework, err = e.seedNote(ctx, reads, out.Seed); err != nil {
			return err
		}
	}

	changed := dirty()
	var p pending
	switch {
	case verb == verbImplementers: // any changed file may add one
	case uses && file == "":
		p = e.pendingFor(ctx, changed, out.Seed)
		if rows, out.Stale, err = dropStale(ctx, reads, p, verb, rows); err != nil {
			return err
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
				return err
			}
		}
		out.Uncommitted, out.UncommittedTotal = p.missing(have, keep)
		changed = nil // said by the lines above, or not at all
	default:
		if _, ok := slices.BinarySearch(changed, fileOfQN(out.Seed)); !ok && file == "" {
			changed = nil
		}
	}
	// Implementers lead a callers list. Impact rows of one file stay together,
	// as a row leaves out the path of the row before it.
	after := func(r Relation) bool { return verb != "impact" && r.Rel != relImplements }
	slices.SortFunc(rows, func(a, b Relation) int {
		return cmp.Or(
			boolCompare(isTestPath(a.File), isTestPath(b.File)),
			cmp.Compare(a.Depth, b.Depth),
			boolCompare(after(a), after(b)),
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
	out.Total, out.Dirty, out.doubt = len(rows), len(changed), map[string]string{}
	for _, row := range rows {
		if why, seen := out.doubt[row.Symbol]; !seen || why != "" {
			out.doubt[row.Symbol] = row.Doubt
		}
	}
	if limit <= 0 && verb == "impact" {
		limit = graphCallerLimit
	} else if limit <= 0 {
		limit = graphSiteLimit
	}
	out.Rows, out.LineTotal, out.Cut = limitLines(rows, limit)
	out.listAll = ask.limit >= everyLimit(out.LineTotal, out.PossibleTotal)
	// The possible sites take the lines of the limit that the rows leave.
	out.Possible = e.listed(&missed, limit, min(limit, out.LineTotal), true)
	// After listed, which adds the files it could not read.
	if note := joinLines([]string{missed.Unsearched, p.notRead()}); note != "" {
		out.Note = strings.TrimPrefix(out.Note+"\n"+note, "\n")
	}
	out.Unverified = missed.Unverified || p.notRead() != ""
	if verb == "callers" || verb == verbImplementers {
		unheld := e.unheldLines(ctx)
		for i, r := range out.Rows {
			if r.Source != nil {
				continue // already read from the working folder
			}
			for _, line := range r.Lines {
				src, err := reads.lineAt(ctx, r.File, line)
				if err != nil {
					return err
				}
				if src == "" && verb == "callers" && (r.Depth > 1 || r.Symbol == r.File+moduleText) {
					if src, err = unheld(r.File, line); err != nil {
						return err
					}
					if src != "" {
						out.Rows[i].added = append(out.Rows[i].added, len(out.Rows[i].Source))
					}
				}
				out.Rows[i].Source = append(out.Rows[i].Source, src)
			}
		}
	}
	return nil
}

// headState is whether the index still mirrors HEAD, else the store's freshness
// label.
func (e *Engine) headState(ctx context.Context) (string, error) {
	if e.outdated(ctx) {
		return headOutdated, nil
	}
	if head := store.HeadSync(ctx, e.st); head != store.HeadSyncUnknown {
		return head, nil
	}
	els, err := e.st.ElementPresence(ctx)
	if err != nil {
		return "", err
	}
	return e.freshness(ctx, els), nil
}

// limitLines is the leading rows that hold limit lines, the last one cut to fit,
// how many lines all rows hold, and whether any was left out.
func limitLines(rows []Relation, limit int) (kept []Relation, total int, cut bool) {
	n := len(rows)
	for i := range rows {
		lines := max(len(rows[i].Lines), 1)
		if total+lines > limit && i < n {
			n = i
			if room := limit - total; room > 0 {
				n = i + 1
				rows[i].uncut = rows[i].Lines
				rows[i].Lines = rows[i].Lines[:room]
				rows[i].Source = rows[i].Source[:min(len(rows[i].Source), room)]
			}
		}
		total += lines
	}
	return rows[:n], total, total > limit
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

const (
	relImplements = "implements"
	relReferences = "references"
)

// relInherits is what a class or interface extends.
const relInherits = "inherits_from"

var errCalleeDepth = badValue("callees lists direct calls only: depth applies to callers and impact", "drop depth, or ask callers or impact")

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
			rows, _, cut, err := e.siteRows(ctx, reads, el, via.Symbol, true, "")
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
					if byStrength(r, next[i]) < 0 {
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

// byStrength orders two ways one symbol is related: the certain one first, then
// the more direct relationship. Which one a row reports must not depend on the
// order they were read in.
func byStrength(a, b Relation) int {
	rank := func(rel string) int {
		return slices.Index([]string{"calls", "references", "calls-impl"}, rel)
	}
	return cmp.Or(boolCompare(a.Doubt != "", b.Doubt != ""), cmp.Compare(rank(a.Rel), rank(b.Rel)), cmp.Compare(a.Doubt, b.Doubt))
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
// from, all of them. A bare name shared by types as well as callables is
// ambiguous too.
func (e *Engine) relationSeeds(ctx context.Context, symbol string) ([]string, error) {
	symbol = strings.TrimSpace(symbol)
	if !strings.ContainsAny(symbol, "./:") {
		els, err := e.st.FindNamed(ctx, symbol)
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
	seeds, _, err := e.allGraphSeeds(ctx, symbol)
	if err != nil {
		return nil, err
	}
	if other, err := e.unindexedSpelling(ctx, symbol, seeds); err != nil {
		return nil, err
	} else if other {
		return nil, &UnknownSymbolError{Symbol: symbol, Suggestions: seeds[:min(len(seeds), answeredCandidates)]}
	}
	return seeds, nil
}

func fileOfQN(qn string) string {
	file, _, _ := strings.Cut(qn, "::")
	return file
}

// siteRows is the callers or callees of seed: one row per caller with its use
// lines, or per callee at its definition.
func (e *Engine) siteRows(ctx context.Context, reads qnReads, seed store.Element, qn string, incoming bool, relType string) ([]Relation, goImplementers, bool, error) {
	var impls goImplementers
	walk, bySeed, truncated, err := e.walkSites(ctx, []string{qn}, incoming, relType)
	if err != nil {
		return nil, impls, false, err
	}
	spec := graph.IsInterfaceSpec(seed)
	// One entry per use: a certain edge wins over a doubtful one.
	type use struct {
		qn   string
		line int
	}
	best := map[use]graph.Site{}
	rel := map[use]Relation{}
	type group struct{ qn, rel, doubt string }
	calls := map[group][]int{} // callees: the lines of each way of use
	for _, s := range walk {
		for _, site := range bySeed[s] {
			r := Relation{Rel: site.RelType, Depth: 1}
			static := spec && s == qn
			if !incoming {
				el, ok, err := elementByQN(ctx, reads, site.QN)
				if err != nil {
					return nil, impls, false, err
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
				if site.Line > 0 {
					g := group{site.QN, r.Rel, r.Doubt}
					calls[g] = append(calls[g], site.Line)
				}
			}
			old, seen := rel[k]
			if seen && byStrength(old, r) <= 0 {
				continue
			}
			best[k], rel[k] = site, r
		}
	}
	rows := map[group]*Relation{}
	// In order, so that the row a use starts does not change between runs.
	for _, k := range slices.SortedFunc(maps.Keys(rel), func(a, b use) int {
		return cmp.Or(cmp.Compare(a.qn, b.qn), cmp.Compare(a.line, b.line))
	}) {
		r := rel[k]
		g := group{k.qn, r.Rel, r.Doubt}
		row := rows[g]
		if row == nil {
			r.File, r.Symbol = best[k].File, k.qn
			// The definition: the callee's place, and the fallback for a
			// caller whose edge carries no use line.
			if !incoming || k.line == 0 {
				el, ok, err := elementByQN(ctx, reads, k.qn)
				if err != nil {
					return nil, impls, false, err
				}
				if !incoming {
					r.File = fileOfQN(k.qn)
				}
				if ok {
					r.File, r.Lines = el.FilePath, []int{el.LineStart}
				}
			}
			if !incoming {
				r.At = slices.Compact(slices.Sorted(slices.Values(calls[g])))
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
	// The strongest row of a symbol comes first: a deeper walk goes through it.
	slices.SortFunc(out, func(a, b Relation) int {
		return cmp.Or(cmp.Compare(a.Symbol, b.Symbol), byStrength(a, b))
	})
	// A rel_type filters the sites; the implementers are listed beside them,
	// as the JSON answer does.
	if incoming {
		if impls, err = e.implementers(ctx, seed); err != nil {
			return nil, impls, false, err
		}
		for _, m := range impls.list {
			r := Relation{File: m.FilePath, Lines: []int{m.LineStart}, Symbol: m.QualifiedName, Rel: relImplements, Depth: 1}
			if impls.unsure[m.QualifiedName] {
				r.Doubt = doubtName
			}
			if impls.extends[m.QualifiedName] {
				r.Rel = relInherits
			}
			out = append(out, r)
		}
	}
	return out, impls, truncated, nil
}

// oneRowPerClause joins the two ways a class is listed for the clause that
// says it is one of the seed: the clause is a use of the name too.
func oneRowPerClause(rows []Relation) []Relation {
	for i := 0; i < len(rows); i++ {
		said := rows[i]
		if said.Rel != relImplements && said.Rel != relInherits || said.Depth != 1 {
			continue
		}
		k := slices.IndexFunc(rows, func(r Relation) bool {
			return r.Symbol == said.Symbol && r.Rel == relReferences && r.Depth == 1 && r.Doubt == said.Doubt
		})
		if k < 0 {
			continue
		}
		rows[i].Lines, rows[i].Source = rows[k].Lines, rows[k].Source
		rows = slices.Delete(rows, k, k+1)
		if k < i {
			i--
		}
	}
	return rows
}

// implementerRows is the implements rows of the callers of qn, one per symbol.
func (e *Engine) implementerRows(ctx context.Context, reads qnReads, seed store.Element, qn string) ([]Relation, goImplementers, bool, error) {
	rows, impls, truncated, err := e.siteRows(ctx, reads, seed, qn, true, relImplements)
	seen := map[string]bool{}
	rows = slices.DeleteFunc(rows, func(r Relation) bool {
		drop := r.Rel != relImplements && !impls.extends[r.Symbol] || seen[r.Symbol]
		seen[r.Symbol] = true
		return drop
	})
	return rows, impls, truncated, err
}

// implementersNote says why a list of implementers is not the whole truth:
// seed is nothing one implements, or one whose implementers are not checked.
func (e *Engine) implementersNote(ctx context.Context, reads qnReads, seed store.Element, impls goImplementers) (note string, unverified bool, err error) {
	if seed.Language != "go" {
		return "", true, nil // a class can match without saying so
	}
	if impls.note != "" || impls.unverified() || len(impls.list) > 0 || graph.IsInterfaceSpec(seed) {
		return impls.note, impls.unverified(), nil
	}
	if seed.ElementType == "type" {
		g, err := e.newGoSet(ctx)
		if err != nil {
			return "", false, err
		}
		set := goMethodSet{methods: map[string]goSig{}}
		if g.typeSet(seed, &set, map[string]bool{}) {
			return "", false, g.err
		}
	}
	return fmt.Sprintf("%s is a %s, not an interface or a method of one: nothing implements it", seed.Name, seed.ElementType), false, nil
}

// impactRows is the dependents of the seeds, each with the edge it was reached
// through, and what to search for that could add more. A row reached only
// through a doubtful edge is doubtful. Only the rows that can be among the
// limit listed carry their definition line.
func (e *Engine) impactRows(ctx context.Context, reads qnReads, seeds []string, depth, limit int, keep func(string) bool) ([]Relation, *sought, graph.Bounds, error) {
	type edge struct {
		target, rel string
		confidence  float64
	}
	toward := map[string][]edge{}
	hits, bounds, err := graph.ImpactFrom(ctx, impactReads(reads, seeds, depth), seeds, depth, func(r store.Relationship) {
		toward[r.Source] = append(toward[r.Source], edge{r.Target, r.RelType, r.Confidence})
	})
	if err != nil {
		return nil, nil, graph.Bounds{}, err
	}
	locate := func(r *Relation) error {
		el, found, err := elementByQN(ctx, reads, r.Symbol)
		if found {
			r.File, r.Lines = el.FilePath, []int{el.LineStart}
		}
		return err
	}
	at := map[string]int{}
	for _, h := range hits {
		at[h.QN] = h.Depth
	}
	doubt := map[string]string{}
	var out []Relation
	// The hits come level by level, so a parent's doubt is known.
	for _, h := range hits {
		if h.Depth == 0 {
			continue
		}
		r := Relation{Symbol: h.QN, File: fileOfQN(h.QN), Depth: h.Depth}
		// A name without "::" does not spell its file.
		if r.File == h.QN {
			if err := locate(&r); err != nil {
				return nil, nil, graph.Bounds{}, err
			}
		}
		var best Relation
		for _, to := range toward[h.QN] {
			if d, ok := at[to.target]; !ok || d != h.Depth-1 {
				continue
			}
			target, ok, err := elementByQN(ctx, reads, to.target)
			if err != nil {
				return nil, nil, graph.Bounds{}, err
			}
			why := siteDoubt(r.File, to.confidence, ok && graph.IsInterfaceSpec(target))
			if to.rel == "contains" {
				why = ""
			}
			way := Relation{Rel: to.rel, Doubt: cmp.Or(why, doubt[to.target])}
			if best.Rel == "" || byStrength(way, best) < 0 {
				best = way
			}
		}
		r.Rel, r.Doubt = best.Rel, best.Doubt
		doubt[h.QN] = r.Doubt
		out = append(out, r)
	}
	if limit <= 0 {
		limit = graphCallerLimit
	}
	// The listed rows are the first limit kept ones in the answer's order, which
	// their lines settle only within one file and depth.
	listed := func(a, b Relation) int {
		return cmp.Or(boolCompare(isTestPath(a.File), isTestPath(b.File)), cmp.Compare(a.Depth, b.Depth), cmp.Compare(a.File, b.File))
	}
	order := make([]int, 0, len(out))
	for i := range out {
		if keep(out[i].File) {
			order = append(order, i)
		}
	}
	slices.SortStableFunc(order, func(a, b int) int { return listed(out[a], out[b]) })
	for n, i := range order {
		if n >= limit && listed(out[order[limit-1]], out[i]) != 0 {
			break
		}
		if out[i].Lines == nil {
			if err := locate(&out[i]); err != nil {
				return nil, nil, graph.Bounds{}, err
			}
		}
	}
	return out, impactSought(hits, bounds), bounds, nil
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
