package core

// The compact form of a query answer: one line per result and a state line. It
// is the one renderer of every surface: the default of the MCP query tool,
// `leankg query --compress`, and format=compact on REST, ConnectRPC and the web
// API.

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/FreePeak/LeanKG/internal/budget"
	"github.com/FreePeak/LeanKG/internal/errs"
	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/store"
	"github.com/FreePeak/LeanKG/internal/telemetry"
)

// ContractVersion is the version of the input and output contract, stated by
// status and the query tool's schema.
const ContractVersion = 1

// The answer forms a query request may ask for.
const (
	FormatCompact = "compact"
	FormatJSON    = "json"
)

// Compactable reports whether action has a compact form.
func Compactable(action string) bool {
	return isSearchAction(action) || IsRelationVerb(action) || action == "context" || action == "path" || action == actionEntrypoints
}

// isSearchAction reports whether action answers with a hit list.
func isSearchAction(action string) bool {
	switch action {
	case "", "search", "exact", "element", "fuzzy", "semantic":
		return true
	}
	return false
}

// CompactStyle is what differs between surfaces in a compact answer.
type CompactStyle struct {
	CLI    bool   // next steps are spelled as commands and flags
	Suffix string // CLI: completes the command an ambiguous symbol suggests
	// SnippetOnly leaves a hit's source line out unless the hit's own snippet
	// covers it, so that no element is read again.
	SnippetOnly bool
	maxBytes    int     // the token budget; 0 is uncut
	leftOut     *int    // where a renderer adds the bytes the budget left out
	open        *bool   // set when a state line does not say complete
	mark        *string // the worst state line, as an answer mark
	literal     bool    // a literal constant is asked about, or on the path
	rebuild     string  // how to index, when "this folder" is not the one to
	deep        deepWords
}

// leave counts n bytes of answer that the budget left out.
func (s CompactStyle) leave(n int) {
	if s.leftOut != nil {
		*s.leftOut += n
	}
}

func (s CompactStyle) limit(n int) string {
	if s.CLI {
		return "--limit " + strconv.Itoa(n)
	}
	return "limit=" + strconv.Itoa(n)
}

// tokenBudget spells the budget that holds bytes of answer.
func (s CompactStyle) tokenBudget(bytes int) string {
	return "token_budget=" + strconv.Itoa((bytes+budget.TokenCharsPerToken-1)/budget.TokenCharsPerToken)
}

func (s CompactStyle) reindex() string {
	if s.rebuild != "" {
		return s.rebuild
	}
	if s.CLI {
		return "run: leankg index ."
	}
	return "run import action=repo"
}

// ShellQuote returns s as one POSIX shell word. A word of plain path characters
// is returned unchanged, so ordinary paths keep their command text; any other
// word is single-quoted.
func ShellQuote(s string) string {
	if s != "" && !strings.ContainsFunc(s, needsShellQuote) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// needsShellQuote reports whether r would not be read literally in an unquoted
// shell word.
func needsShellQuote(r rune) bool {
	return !(unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune("/._-+:,@%", r))
}

// OneLine is s with every line break and control character blanked. An answer
// is read line by line, so a break inside a value from outside (a query, a
// path, a name, a line of source) could forge a line of it.
func OneLine(s string) string {
	return strings.Map(func(r rune) rune {
		if r != '\t' && (unicode.IsControl(r) || r == '\u2028' || r == '\u2029') {
			return ' '
		}
		return r
	}, s)
}

// answerText is a compact answer under construction. It is written a whole line
// at a time, and OneLine keeps each value inside its line.
type answerText struct{ strings.Builder }

func (a *answerText) line(format string, args ...any) {
	a.WriteString(OneLine(fmt.Sprintf(format, args...)))
	a.WriteByte('\n')
}

// Compact answers req in the compact form. raw is the structured answer behind
// the text, for accounting.
func (e *Engine) Compact(ctx context.Context, req QueryRequest) (text string, raw map[string]any, err error) {
	ctx, misses := store.CollectMisses(ctx)
	text, raw, err = e.compact(ctx, req)
	if why := sourceMissed(misses); why != "" && err == nil {
		text += "-- source not available: " + why + "\n"
		req.Style.note(telemetry.MarkNotVerified)
	}
	return text, raw, err
}

// sourceMissed is why an answer lacks source, with what to do about it; ""
// when it lacks none.
func sourceMissed(misses *store.Misses) string {
	why := misses.Reason()
	if why == "" {
		return ""
	}
	return why + "; index behind, run `leankg index`"
}

func (e *Engine) compact(ctx context.Context, req QueryRequest) (text string, raw map[string]any, err error) {
	req.Action = CanonicalAction(req.Action)
	switch {
	case !Compactable(req.Action):
		return "", nil, errs.NewError(errs.InvalidParam, fmt.Sprintf("action %q has no compact form", req.Action),
			"drop format, or send format=json")
	}
	if b, ok := e.parentOf(ctx); ok {
		return b.Compact(ctx, req)
	}
	if err := e.unlisted(ctx); err != nil {
		return "", nil, err
	}
	if !isSearchAction(req.Action) {
		to, _ := req.Args["to"].(string)
		if req.Style.literal, err = e.namesLiteral(ctx, req.Query, to); err != nil {
			return "", nil, e.scrubPaths(err)
		}
	}
	switch {
	case IsRelationVerb(req.Action):
		text, raw, err = e.compactRelations(ctx, req)
		return text, raw, e.scrubPaths(err)
	case req.Action == "path":
		text, raw, err = e.compactPath(ctx, req)
		return text, raw, e.scrubPaths(err)
	}
	if req.Action == actionEntrypoints {
		return e.compactEntrypoints(ctx, req)
	}
	if req.Action == "context" {
		return e.compactContext(ctx, req)
	}
	return e.compactSearch(ctx, req)
}

// compactRelations answers callers, callees and impact from the store alone.
func (e *Engine) compactRelations(ctx context.Context, req QueryRequest) (string, map[string]any, error) {
	a, err := decodeArgs[graphArgs](req.Args)
	if err != nil {
		return "", nil, err
	}
	if _, err := parseFusionWeight(a.Weight); err != nil {
		return "", nil, err
	}
	depth := 0 // the verb's own default
	if a.Depth != nil {
		depth = *a.Depth
	}
	if ctx, err = a.scanned(ctx); err != nil {
		return "", nil, err
	}
	res, err := e.Relations(ctx, req.Action, req.Query, depth, req.Limit, a.Scope, a.RelType)
	var unknown *UnknownSymbolError
	if errors.As(err, &unknown) || errors.Is(err, ErrFileNotIndexed) {
		raw := map[string]any{"hits": []any{}}
		e.stampAccess(ctx, raw, false)
		text, err := e.MissName(ctx, req.Query, unknown, nil, req.Style)
		return text, raw, err
	}
	if err == nil {
		req.Style.deep, err = e.deepWords(ctx, req.Action, a.Scope, a.RelType, req.Limit, &res)
	}
	if err == nil {
		err = e.nameRows(ctx, req.Action, &res)
	}
	if err == nil {
		e.markBuilds(&res, map[string]string{})
	}
	if err != nil {
		return "", nil, err
	}
	text := fitRelations(req.Action, req.Query, req.Style, res)
	freshness, unchecked := store.FreshnessFresh, ""
	var hits []any
	old := false
	for _, g := range append([]Relations{res}, res.Groups...) {
		old = old || g.Head == headOutdated
		if g.Head == headOutdated || g.Head == store.HeadSyncStale || g.Head == store.FreshnessPossiblyStale || g.Dirty > 0 {
			freshness = store.FreshnessPossiblyStale
		}
		unchecked = cmp.Or(unchecked, g.Unchecked)
		for _, r := range g.Rows {
			hits = append(hits, map[string]any{"file_path": r.File})
		}
	}
	raw := map[string]any{"freshness": freshness,
		"retrieval": map[string]any{"rung": "graph", "reason": req.Action + " from seed " + res.Seed}}
	stampUnchecked(raw, unchecked)
	if old {
		raw[outdatedField] = OutdatedReason
	}
	// No row of a known or ambiguous name is no miss: as the JSON answer, say
	// nothing about hits rather than none.
	if len(hits) > 0 {
		raw["hits"] = hits
	}
	e.stampAccess(ctx, raw, false)
	return text, raw, nil
}

// fitRelations renders res within the style's budget: rows are dropped from the
// end, the symbols of one name share the budget, and a cut names the budget that
// holds the whole answer.
func fitRelations(verb, symbol string, style CompactStyle, res Relations) string {
	text, asked := renderRelations(verb, symbol, style, res), res
	if style.maxBytes <= 0 {
		return text
	}
	// A list the limit cut and the budget could not hold either: the call that
	// lists it all has to raise both.
	need := len(text)
	for _, g := range append([]Relations{res}, res.Groups...) {
		need += g.possibleBytes
	}
	if need > style.maxBytes {
		res.needBytes, res.Groups = need, slices.Clone(res.Groups)
		for i := range res.Groups {
			res.Groups[i].needBytes = need
		}
		text = renderRelations(verb, symbol, style, res)
	}
	if len(text) <= style.maxBytes {
		return text
	}
	if bare, took := unadded(asked, len(text)-style.maxBytes); took {
		return fitRelations(verb, symbol, style, bare)
	}
	full := len(text)
	if len(res.Groups) == 0 {
		text = renderRelations(verb, symbol, style, cutRows(verb, symbol, style, res, full))
		style.leave(full - len(text))
		return text
	}
	res.Groups = slices.Clone(res.Groups)
	sizes, header := make([]int, len(res.Groups)), full
	for i, g := range res.Groups {
		sizes[i] = len(renderRelations(verb, g.Seed, style, g))
		header -= sizes[i]
	}
	for i, share := range shares(sizes, style.maxBytes-header) {
		part := style
		part.maxBytes = share
		res.Groups[i] = cutRows(verb, res.Groups[i].Seed, part, res.Groups[i], full)
	}
	text = renderRelations(verb, symbol, style, res)
	style.leave(full - len(text))
	return text
}

// filesNamed is how many files fileCounts names.
const filesNamed = 5

// fileCounts is "file n, file n, N more files n" for rows, the fullest first.
func fileCounts(rows []Relation) string {
	count := map[string]int{}
	for _, r := range rows {
		count[r.File]++
	}
	files := slices.SortedFunc(maps.Keys(count), func(a, b string) int { return cmp.Or(count[b]-count[a], cmp.Compare(a, b)) })
	var parts []string
	rest := len(rows)
	for _, f := range files[:min(len(files), filesNamed)] {
		parts = append(parts, fmt.Sprintf("%s %d", OneLine(f), count[f]))
		rest -= count[f]
	}
	if n := len(files) - filesNamed; n > 0 {
		parts = append(parts, fmt.Sprintf("%d more files %d", n, rest))
	}
	return strings.Join(parts, ", ")
}

// possibleFiles is how many files an impact answer names the possible sites of,
// and fileLines how many lines of each.
const possibleFiles, fileLines = 8, 8

// byFile is the sites as one row "file:line,line" per file, in the order the
// files first appear, and how many sites the rows name. Unless all, only the
// first files and lines are named.
func byFile(sites []string, all bool) (rows []string, named int) {
	var files []string
	lines := map[string][]string{}
	for _, site := range sites {
		at, _, _ := strings.Cut(site, " | ")
		file, line := splitSite(at)
		if lines[file] == nil {
			files = append(files, file)
		}
		lines[file] = append(lines[file], strconv.Itoa(line))
	}
	for i, file := range files {
		if !all && i == possibleFiles {
			break
		}
		of := lines[file]
		if !all {
			of = of[:min(len(of), fileLines)]
		}
		named += len(of)
		rows = append(rows, file+":"+strings.Join(of, ","))
	}
	return rows, named
}

// cutRows drops rows from the end of res until it renders within the budget;
// full is what the answer takes uncut.
func cutRows(verb, symbol string, style CompactStyle, res Relations, full int) Relations {
	listed, limited := len(res.Rows), res.Cut
	res.possibleListed = len(res.Possible)
	for {
		text := renderRelations(verb, symbol, style, res)
		if len(text) <= style.maxBytes || len(res.Rows)+len(res.Possible) == 0 {
			return res
		}
		res.fullBytes, res.listed, res.limited = full, listed, limited
		// Possible sites go first: a certain row outranks them.
		if n := len(res.Possible); n > 0 {
			if near := nearOnly(res.Possible, res.far, possibleNear); len(near) < n {
				res.Possible = near
				continue
			}
			for over := len(text) - style.maxBytes; over > 0 && n > 0; n-- {
				over -= len(res.Possible[n-1])
			}
			res.Possible = res.Possible[:n]
			continue
		}
		keep := len(res.Rows) * style.maxBytes / len(text)
		n := min(keep, len(res.Rows)-1)
		res.leftOut = append(slices.Clone(res.Rows[n:]), res.leftOut...)
		res.Rows, res.Cut = res.Rows[:n], true
	}
}

// shares splits room between parts of the sizes given: a part that fits an equal
// share gets its size, and the larger ones share what is left equally.
func shares(sizes []int, room int) []int {
	order := make([]int, len(sizes))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(sizes[a], sizes[b]) })
	out := make([]int, len(sizes))
	for n, i := range order {
		out[i] = min(sizes[i], max(room, 0)/(len(order)-n))
		room -= out[i]
	}
	return out
}

// SearchElements is the whole elements behind a search's hits, and the line
// that says what else there is to know: not found, cut, or a stale index.
func (e *Engine) SearchElements(ctx context.Context, req QueryRequest) (els []store.Element, notice string, err error) {
	ctx, misses := store.CollectMisses(ctx)
	defer func() {
		if why := sourceMissed(misses); why != "" && err == nil {
			notice += "-- source not available: " + why + "\n"
		}
	}()
	req.Format = FormatCompact // the notice is the compact state line
	resp, err := e.Query(ctx, req)
	if err != nil {
		return nil, "", err
	}
	els, err = e.HitElements(ctx, hitsOf(resp), true)
	if err != nil {
		return nil, "", err
	}
	if len(hitsOf(resp)) == 0 {
		notice, err := e.Miss(ctx, req.Query, Strings(resp["did_you_mean"]), resp, req.Style)
		return els, notice, err
	}
	return els, searchState(resp, req.Style, ""), nil
}

// hitLines is one line per element, in the order given:
// "path:line name | source line", marking the hits in changed files.
func hitLines(els []store.Element, hits []map[string]any) []string {
	lines := make([]string, 0, len(els))
	for i, el := range els {
		line := fmt.Sprintf("%s:%d %s", el.FilePath, el.LineStart, el.Name)
		if i < len(hits) && hits[i]["file_changed"] == true {
			line += " (file changed)"
		}
		if src := SourceLine(el, el.LineStart); src != "" {
			line += " | " + src
		}
		lines = append(lines, OneLine(line)+"\n")
	}
	return lines
}

// A search of longSearch words or more is a search by meaning: the caller's
// model picks from the rows, so the compact form lists more of them, weak ones
// too. 30 rows held the target as often as 40 did.
const (
	longSearch = 8
	choiceRows = 30
)

// compactSearch is one line per hit of the search ladder.
func (e *Engine) compactSearch(ctx context.Context, req QueryRequest) (string, map[string]any, error) {
	req.Format = FormatCompact
	if req.Limit <= 0 && len(strings.Fields(req.Query)) >= longSearch {
		req.Limit, req.wholeRanking = choiceRows, true
	}
	resp, err := e.Query(ctx, req)
	if err != nil {
		return "", resp, err
	}
	hits := hitsOf(resp)
	els, err := e.HitElements(ctx, hits, !req.Style.SnippetOnly)
	if err != nil {
		return "", resp, err
	}
	lines := hitLines(els, hits)
	if len(els) == 0 {
		text, err := e.Miss(ctx, req.Query, Strings(resp["did_you_mean"]), resp, req.Style)
		return text, resp, err
	}
	var tail string
	if low, _ := resp["retrieval"].(map[string]any); low["confidence"] == "low" {
		tail = "-- low confidence: may not be about this codebase\n"
	}
	extras, err := e.rowExtras(ctx, req, hits, els, lines)
	if err != nil {
		return "", resp, err
	}
	// The budget is taken from the hits first, then said.
	reserved := len(tail) + stateRoom
	kept, dropped := fitLines(lines, reserved, req.Style.maxBytes)
	var advice string
	if dropped {
		full, of := reserved, "all"
		for i, l := range lines {
			full += len(l)
			if i >= len(kept) {
				req.Style.leave(len(l))
			}
		}
		if resp["truncated"] == true { // the limit cut too
			of = strconv.Itoa(len(lines))
		}
		advice = " (" + req.Style.tokenBudget(full) + " for " + of + ")"
		resp["truncated"] = true
	}
	return withExtras(kept, extras, reserved, req.Style.maxBytes) + tail + searchState(resp, req.Style, advice), resp, nil
}

// stateRoom is what a state line needs of the budget.
const stateRoom = 100

// fitLines is the leading lines that fit maxBytes beside reserved bytes, and
// whether any were dropped. maxBytes 0 keeps every line.
func fitLines(lines []string, reserved, maxBytes int) ([]string, bool) {
	if maxBytes <= 0 {
		return lines, false
	}
	size := reserved
	for i, l := range lines {
		if size += len(l); size > maxBytes {
			return lines[:i], true
		}
	}
	return lines, false
}

// HitElements is the elements behind search hits, in their order. With full it
// reads each element again, so its content is whole; else it is the hit's own
// snippet.
func (e *Engine) HitElements(ctx context.Context, hits []map[string]any, full bool) ([]store.Element, error) {
	out := make([]store.Element, 0, len(hits))
	files := map[string][]store.Element{}
	for _, h := range hits {
		el := store.Element{}
		el.QualifiedName, _ = h["qualified_name"].(string)
		el.ElementType, _ = h["element_type"].(string)
		el.Name, _ = h["name"].(string)
		el.FilePath, _ = h["file_path"].(string)
		el.LineStart, _ = h["line_start"].(int)
		el.LineEnd, _ = h["line_end"].(int)
		el.Language, _ = h["language"].(string)
		el.ParentQualified, _ = h["parent_qualified"].(string)
		el.Content, _ = h["content"].(string)
		if h["interface_spec"] == true {
			el.Metadata = map[string]any{"interface_spec": true}
		}
		if h[index.DeclarationKey] == true {
			el.Metadata = map[string]any{index.DeclarationKey: true}
		}
		// A cut snippet does not end where the element does, so its lines have
		// no number; a whole read below replaces it.
		if len(el.Content) >= hitSnippetBytes && strings.HasSuffix(el.Content, "…") {
			el.Content = ""
		}
		if full {
			els, err := inFile(ctx, files, el.FilePath, e.st.ElementsInFile)
			if err != nil {
				return nil, err
			}
			for _, one := range els {
				if one.QualifiedName == el.QualifiedName && one.LineStart == el.LineStart {
					el = one
					break
				}
			}
		}
		out = append(out, el)
	}
	return out, nil
}

// compactContext is an element and one line per direction and edge type, with
// the state that callers and callees give the same element.
func (e *Engine) compactContext(ctx context.Context, req QueryRequest) (string, map[string]any, error) {
	ask := req
	ask.Limit = 0 // every edge; the limit cuts below, where it can be said
	resp, err := e.Query(ctx, ask)
	if err != nil {
		return "", resp, err
	}
	el, found := resp["element"].(store.Element)
	if !found {
		unknown := &UnknownSymbolError{Suggestions: Strings(resp["did_you_mean"])}
		text, err := e.MissName(ctx, req.Query, unknown, resp, req.Style)
		return text, resp, err
	}
	env, err := decodeKnownArgs[envelopeArgs](req.Args)
	if err != nil {
		return "", resp, err
	}
	keep, scope, err := graphScope(env.Scope)
	if err != nil {
		return "", resp, err
	}
	// A limit of one reads one source line; what is open and in doubt is
	// counted over every row.
	in, err := e.Relations(ctx, "callers", el.QualifiedName, 0, 1, env.Scope)
	if err != nil {
		return "", resp, err
	}
	out, err := e.Relations(ctx, "callees", el.QualifiedName, 0, 1, env.Scope)
	if err != nil {
		return "", resp, err
	}
	seeds, err := e.relationSeeds(ctx, req.Query)
	if err != nil {
		return "", resp, err
	}

	head := fmt.Sprintf("%s:%d %s %s", el.FilePath, el.LineStart, el.QualifiedName, el.ElementType)
	if src := SourceLine(el, el.LineStart); src != "" {
		head += " | " + src
	}
	lines := []listLine{{head: head}}
	inScope := func(names []string) []string {
		return slices.DeleteFunc(names, func(qn string) bool { return !keep(fileOfQN(qn)) })
	}
	uncertain := 0
	for _, dir := range []struct {
		key, arrow string
		doubt      map[string]string
		uses       []string // the edge types that dir's doubts are about
	}{
		{"incoming", "<-", in.doubt, []string{"calls", "references", relImplements}},
		{"outgoing", "->", out.doubt, []string{"calls"}},
	} {
		edges, _ := resp[dir.key].(map[string]any)
		for _, rel := range slices.Sorted(maps.Keys(edges)) {
			names := inScope(slices.Clone(Strings(edges[rel])))
			for i, qn := range names {
				if why := dir.doubt[qn]; why != "" && slices.Contains(dir.uses, rel) {
					names[i], uncertain = qn+" ?"+why, uncertain+1
				}
			}
			if len(names) > 0 {
				lines = append(lines, listLine{head: dir.arrow + " " + rel + ":", open: " ", names: names, total: len(names)})
			}
		}
	}
	if split, ok := resp["incoming_imports_summary"].(map[string]int); ok {
		only := inScope(slices.Clone(Strings(resp["incoming_imports_test_only"])))
		lines = append(lines, listLine{head: fmt.Sprintf("importers: %d non-test, %d test only", split["non_test"], split["test_only"]),
			open: " (", names: only, close: ")", total: len(only)})
	}
	var cuts []string
	others := slices.DeleteFunc(slices.Clone(seeds), func(qn string) bool { return qn == el.QualifiedName })
	if len(seeds) > 1 {
		lines = append(lines, listLine{head: "also named " + req.Query + " (not answered; pass one qualified name):",
			open: " ", names: others[:min(len(others), compactCandidates)], total: len(others)})
		cuts = append(cuts, fmt.Sprintf("1 of %d symbols answered", len(seeds)))
	} else if guidance, _ := resp["guidance"].(string); guidance != "" {
		lines = append(lines, listLine{head: "note: " + guidance})
	}
	folded := otherSpelling(req.Query, seeds)
	if folded && len(seeds) > 1 {
		lines = append(lines, listLine{head: spellingNote(req.Query, el.QualifiedName)})
	}
	if in.ByFramework && in.Total == 0 {
		lines = append(lines, listLine{head: "note: " + in.Note})
	}

	text, cutBy := fitList(lines, stateRoom+len(el.QualifiedName), req.Limit, req.Style)
	if cutBy != "" {
		cuts = append([]string{cutBy + " for all"}, cuts...)
	}
	var words []string
	if len(cuts) > 0 {
		words = append(words, "cut ("+strings.Join(cuts, "; ")+")")
	}
	open := Relations{PossibleTotal: in.PossibleTotal + out.PossibleTotal, PossibleTests: in.PossibleTests + out.PossibleTests,
		PossibleAtLeast: in.PossibleAtLeast || out.PossibleAtLeast,
		Unverified:      folded || in.unverified() || out.unverified() || in.unread != nil || out.unread != nil}
	words = append(words, open.openWords(req.Style)...)
	seed, detail := el.QualifiedName, ""
	if scope != ScopeAll {
		seed += " (tests left out)"
	}
	if uncertain > 0 {
		detail = fmt.Sprintf("; %d uncertain (?)", uncertain)
	}
	var foot answerText
	foot.line("-- context of %s: %s", seed, state(words, detail, worstIndex(answerIndex(resp), in.indexState(), out.indexState()), req.Style))
	return text + foot.String(), resp, nil
}

// listLine is a line of an answer that lists names: head, then as many of the
// names as there is room for between open and close, and the total when that is
// not all of them.
type listLine struct {
	head, open, close string
	names             []string
	total             int
}

// render is the line with its first n names.
func (l listLine) render(n int) string {
	line := l.head
	if n > 0 {
		line += l.open + strings.Join(l.names[:n], ", ") + l.close
	}
	if n < l.total {
		line += fmt.Sprintf(" (%d of %d)", n, l.total)
	}
	return OneLine(line) + "\n"
}

// fit is the line with as many names as room bytes hold.
func (l listLine) fit(room int) (string, int) {
	// What the names take beside the rest, at the widest the count can be.
	rest := len(l.head) + len(l.open) + len(l.close) + len(fmt.Sprintf(" (%d of %d)\n", l.total, l.total))
	n := 0
	for size := rest; n < len(l.names); n++ {
		if size += len(l.names[n]) + len(", "); size-len(", ") > room {
			break
		}
	}
	return l.render(n), n
}

// fitList renders lines with at most limit names each, sharing the style's
// budget beside reserved bytes, and names the settings that would give all of
// them, "" when nothing is left out.
func fitList(lines []listLine, reserved, limit int, style CompactStyle) (text, cutBy string) {
	whole, fixed, most := reserved, reserved, 0
	sizes := make([]int, len(lines))
	for i, l := range lines {
		whole += len(l.render(len(l.names)))
		if limit > 0 && len(l.names) > limit {
			most = max(most, len(l.names))
			lines[i].names = l.names[:limit]
		}
		sizes[i] = len(lines[i].render(len(lines[i].names)))
		if len(l.names) == 0 {
			fixed, sizes[i] = fixed+sizes[i], 0
		}
	}
	room := shares(sizes, style.maxBytes-fixed)
	var b strings.Builder
	overBudget := false
	for i, l := range lines {
		n := len(l.names)
		line := l.render(n)
		if style.maxBytes > 0 && len(line) > room[i] && n > 0 {
			var kept int
			whole := len(line)
			line, kept = l.fit(room[i])
			style.leave(whole - len(line))
			overBudget = overBudget || kept < n
		}
		b.WriteString(line)
	}
	var settings []string
	if most > 0 {
		settings = append(settings, style.limit(most))
	}
	if overBudget || most > 0 && style.maxBytes > 0 && whole > style.maxBytes {
		settings = append(settings, style.tokenBudget(whole))
	}
	return b.String(), strings.Join(settings, " and ")
}

// Strings reads a string list from a []string or a []any.
func Strings(v any) []string {
	switch l := v.(type) {
	case []string:
		return l
	case []any:
		out := make([]string, 0, len(l))
		for _, item := range l {
			s, _ := item.(string)
			out = append(out, s)
		}
		return out
	}
	return nil
}

// compactBudget is the byte cap of a compact answer of action: the caller's
// token_budget, else the action's cap.
func compactBudget(action string, override int) int {
	if override == 0 {
		action = budgetAction(action)
		if action == "" {
			action = "search"
		}
		override = budget.TokenBudget{}.MaxTokensForTool(action)
	}
	return override * budget.TokenCharsPerToken
}

// The words of the state line.
const (
	stateComplete   = "complete"
	stateUnverified = "not verified"
	stateKnownForms = stateComplete + " for known forms"
	unresolvedWord  = "unresolved="
	indexFresh      = "fresh"
	indexBehind     = "behind"
	indexDirty      = "dirty"
	indexUnchecked  = "unchecked" // followed by why: see uncheckedIndex
)

// uncheckedIndex is the state of an index whose tree git could not check.
func uncheckedIndex(why string) string { return indexUnchecked + ", " + why }

// state ends the state line: what the answer lists (complete, cut, possible=N,
// not verified), detail, and the index (fresh, behind, dirty, unchecked).
// complete is said only of a whole answer from a fresh index, and an index of
// another version verifies nothing.
func state(words []string, detail, index string, style CompactStyle) string {
	if (index == indexOutdated || style.literal) && !slices.Contains(words, stateUnverified) {
		words = append(words, stateUnverified)
	}
	switch {
	case len(words) > 0:
	case index == indexFresh:
		words = []string{stateComplete}
	default:
		words = []string{stateUnverified}
	}
	style.say(words)
	if index == indexBehind || index == indexOutdated {
		index += ", " + style.reindex()
	}
	return strings.Join(words, ", ") + detail + "; index " + index
}

// say records what a state made of words promises: the one decision behind the
// printed state line, the total of a parent folder and the answer mark.
func (s CompactStyle) say(words []string) {
	has := func(start string) bool {
		return slices.ContainsFunc(words, func(w string) bool { return strings.HasPrefix(w, start) })
	}
	whole := len(words) == 1 && words[0] == stateComplete
	if s.open != nil && !whole {
		*s.open = true
	}
	switch {
	case has(stateUnverified):
		s.note(telemetry.MarkNotVerified)
	case whole:
		s.note(telemetry.MarkComplete)
	case slices.Contains(words, stateKnownForms) && !has(unresolvedWord):
		// Whole for the forms that are read only: no claim either way.
	default:
		s.note(telemetry.MarkPartial)
	}
}

// note keeps the worst of the marks of an answer's state lines.
func (s CompactStyle) note(mark string) {
	rank := []string{"", telemetry.MarkComplete, telemetry.MarkPartial, telemetry.MarkNotVerified}
	if s.mark != nil && slices.Index(rank, mark) > slices.Index(rank, *s.mark) {
		*s.mark = mark
	}
}

// ClaimsCompleteness reports whether an answer of action says whether it is
// whole. A search lists its best hits and claims nothing.
func ClaimsCompleteness(action string) bool {
	action = CanonicalAction(action)
	return !isSearchAction(action) && Compactable(action)
}

// answerIndex is the state of the index behind a structured answer.
func answerIndex(resp map[string]any) string {
	if _, ok := resp[outdatedField]; ok {
		return indexOutdated
	}
	if resp["head_sync"] == store.HeadSyncStale {
		return indexBehind
	}
	// Set only on an answer that was fresh: see stampUnchecked.
	if why, ok := resp[uncheckedField].(string); ok {
		return uncheckedIndex(why)
	}
	if resp["freshness"] != store.FreshnessPossiblyStale {
		return indexFresh
	}
	if resp["worktree"] != nil {
		return indexDirty
	}
	return indexBehind
}

// Miss is the answer for a name the index does not hold: not found, with the
// state of the index when it may not hold the name yet, and how to index when
// nothing is indexed. resp is the structured answer, when there is one.
func (e *Engine) Miss(ctx context.Context, what string, suggestions []string, resp map[string]any, style CompactStyle) (string, error) {
	index := answerIndex(resp)
	if e.outdated(ctx) {
		index = indexOutdated
	}
	if index == indexFresh {
		// Any uncommitted file or commit may hold the name.
		if store.HeadSync(ctx, e.st) == store.HeadSyncStale {
			index = indexBehind
		} else {
			index = e.worktreeState(ctx).indexState()
		}
	}
	line := "-- not found: " + what
	if len(suggestions) > 0 {
		line += "; did you mean " + strings.Join(suggestions, ", ") + "?"
	}
	switch index {
	case indexFresh: // unsaid, as for a whole search answer
	case indexBehind, indexOutdated:
		line += "; index " + index + ", " + style.reindex()
	default:
		line += "; index " + index
	}
	var out answerText
	out.line("%s", line)
	present, err := e.st.ElementPresence(ctx)
	if err != nil {
		return "", err // an unreadable index is no miss
	}
	if style.open != nil && (index != indexFresh || present == 0) {
		*style.open = true
	}
	if present == 0 {
		out.line("-- nothing is indexed, %s", style.reindex())
	}
	return out.String(), nil
}

// searchState is the state line of a search, "" for a whole answer from a
// fresh index: the hits alone say that. advice says how to get what was cut.
func searchState(resp map[string]any, style CompactStyle, advice string) string {
	var words []string
	if resp["truncated"] == true {
		words = append(words, "cut"+advice)
	}
	if n, _ := resp[weakLeftOut].(int); n > 0 {
		words = append(words, plural(n, "weaker hit")+" left out")
	}
	index := answerIndex(resp)
	if len(words) == 0 && index == indexFresh {
		return ""
	}
	return "-- " + state(words, "", index, style) + "\n"
}

// atLeast is word for a count that is a lower bound.
func atLeast(lower bool, word string) string {
	if lower {
		return word
	}
	return ""
}

// unverified reports that the uses of the seed could not all be checked. A
// framework that calls the seed is a caller no list holds, said in the note.
func (res Relations) unverified() bool {
	return res.Unverified || res.Asked != "" || res.ByFramework && res.Total == 0
}

// openWords is what the walk could not settle: the possible sites, which may
// not be all of them either, and whether the rest could be checked at all.
func (res Relations) openWords(style CompactStyle) []string {
	var words []string
	if res.PossibleTotal > 0 {
		near := ""
		if res.unread != nil {
			near = " near"
		}
		words = append(words, fmt.Sprintf("possible%s=%d%s%s", atLeast(res.PossibleAtLeast, ">"), res.PossibleTotal, near, InTests(res.PossibleTests)))
	}
	// With no site found, unread files leave the question open.
	if res.unverified() || res.unread != nil && res.PossibleTotal == 0 {
		words = append(words, stateUnverified)
	}
	if res.unread != nil {
		words = append(words, res.unread.words()+" ("+style.fullScan()+" reads them)")
	}
	return words
}

// words says what a bounded question did not read.
func (u *unreadFiles) words() string {
	name := u.names[0]
	switch name { // a word of the state line is not to be read as one
	case stateComplete, "cut", "possible", indexFresh, indexBehind, indexDirty, indexUnchecked:
		name = strconv.Quote(name)
	}
	if n := len(u.names) - 1; n > 0 {
		name += " and " + plural(n, "more name")
	}
	return fmt.Sprintf("%s also in up to %s, not read", name, plural(u.count, "other file"))
}

// fullScan is how a question asks for every file to be read.
func (c CompactStyle) fullScan() string {
	if c.CLI {
		return "--mode full"
	}
	return "mode=full"
}

// indexState is the state of the index behind the answer.
func (res Relations) indexState() string {
	switch {
	case res.Head == headOutdated:
		return indexOutdated
	case res.Head == store.HeadSyncStale || res.Head == store.FreshnessPossiblyStale:
		return indexBehind
	case res.UncommittedTotal > 0 || res.Stale > 0 || res.Dirty > 0 || res.Added:
		return indexDirty
	case res.Unchecked != "":
		return uncheckedIndex(res.Unchecked)
	}
	return indexFresh
}

// indexState is what the tree alone says of an index that holds HEAD.
func (t treeState) indexState() string {
	switch {
	case len(t.files) > 0:
		return indexDirty
	case t.unchecked != "":
		return uncheckedIndex(t.unchecked)
	}
	return indexFresh
}

// worstIndex is the most out of date of the states.
func worstIndex(states ...string) string {
	for _, worst := range []string{indexOutdated, indexBehind, indexDirty, indexUnchecked} {
		if i := slices.IndexFunc(states, func(s string) bool { return strings.HasPrefix(s, worst) }); i >= 0 {
			return states[i]
		}
	}
	return indexFresh
}

// compactCandidates caps the candidates an ambiguous symbol lists.
const compactCandidates = 20

func renderRelations(verb, symbol string, style CompactStyle, res Relations) string {
	var b answerText
	if len(res.Groups) > 0 {
		b.line("%d symbols match %s, each answered below:", len(res.Groups), symbol)
		for _, g := range res.Groups {
			b.WriteString(renderRelations(verb, g.Seed, style, g))
		}
		return b.String()
	}
	if len(res.Candidates) > 0 {
		if res.Asked != "" {
			b.line("no symbol is spelled %s", res.Asked)
		}
		next := "pass one as query"
		if style.CLI {
			next = "run one"
		}
		b.line("ambiguous: %d symbols match %s; %s:", len(res.Candidates), symbol, next)
		for _, qn := range res.Candidates[:min(len(res.Candidates), compactCandidates)] {
			if style.CLI {
				qn = "leankg query " + ShellQuote(qn) + style.Suffix
			}
			b.line("%s", qn)
		}
		var words []string
		if n := len(res.Candidates) - compactCandidates; n > 0 {
			b.line("(%d more: qualify the name)", n)
			words = []string{"cut"}
		}
		// The question itself is not answered yet.
		b.line("-- %s of %s: %s", verb, symbol, state(append(words, stateUnverified), "", res.indexState(), style))
		return b.String()
	}
	// An impact row is short: it leaves out the path of the row before it (a row
	// with no line writes its own), the relation calls and depth 1. A cut drops
	// rows from the end, so a short row keeps the row that names its path.
	short, path, pathLeftOut := verb == "impact", "", false
	if res.Asked != "" {
		b.line("%s", spellingNote(res.Asked, res.Seed))
	}
	if res.Declared != "" {
		b.line("%s", res.Declared)
	}
	for _, r := range res.Rows {
		var row strings.Builder
		if !short || r.File != path || len(r.Lines) == 0 {
			row.WriteString(r.File)
		} else {
			pathLeftOut = true
		}
		path = r.File
		sep := ":"
		for _, line := range r.Lines {
			row.WriteString(sep + strconv.Itoa(line))
			sep = ","
		}
		symbol := strings.TrimPrefix(r.Symbol, r.File+"::")
		row.WriteString(" " + cmp.Or(r.holder, symbol))
		if !short || r.Rel != "calls" {
			row.WriteString(" " + r.Rel)
		}
		if !short || r.Depth != 1 {
			row.WriteString(" d" + strconv.Itoa(r.Depth))
		}
		if r.build != "" {
			row.WriteString(" [" + r.build + "]")
		}
		row.WriteString(style.deep.rows[rowKey{res.Seed, r.File, symbol}])
		if r.Doubt != "" {
			row.WriteString(" ?" + r.Doubt)
		}
		if r.Changed {
			row.WriteString(" (file changed)")
		}
		for i, line := range r.At {
			if i == 0 {
				row.WriteString(" @")
			} else {
				row.WriteString(",")
			}
			row.WriteString(strconv.Itoa(line))
		}
		if len(r.Source) > 0 && r.Source[0] != "" {
			row.WriteString(" | " + r.Source[0])
		}
		b.line("%s", row.String())
		for i := 1; i < len(r.Source); i++ {
			if r.Source[i] != "" {
				b.line("  :%d | %s", r.Lines[i], r.Source[i])
			}
		}
	}
	// An impact answer names its possible sites by file.
	named := len(res.Possible)
	if short {
		var rows []string
		rows, named = byFile(res.Possible, res.listAll)
		for _, row := range rows {
			b.line("%s possible", row)
		}
	}
	previous := ""
	for _, site := range res.Possible {
		if short {
			break
		}
		at, src, _ := strings.Cut(site, " | ")
		name := res.possibleIn[at]
		if file, line := splitSite(at); file == previous {
			at, pathLeftOut = ":"+strconv.Itoa(line), true
		} else {
			previous = file
		}
		if name != "" {
			at += " " + name
		}
		b.line("%s possible | %s", at, src)
	}
	// every is the limit that lists all rows and all possible sites.
	every := everyLimit(res.LineTotal, res.PossibleTotal)
	if n := res.PossibleTotal - named; n > 0 {
		call := style.limit(every)
		switch budgetCut := res.fullBytes > 0 && len(res.Possible) < res.possibleListed; {
		case budgetCut && res.possibleListed == res.PossibleTotal:
			call = style.tokenBudget(res.fullBytes)
		case style.maxBytes > 0 && (budgetCut || res.needBytes > 0):
			call += " " + style.tokenBudget(max(res.needBytes, res.fullBytes))
		}
		b.line("%s", sitesLeft(n, res.far, res.Possible, call))
	}
	if n := res.Implementers; n > 0 {
		ask := "action=" + verbImplementers
		if style.CLI {
			ask = "--action " + verbImplementers
		}
		unsure := ""
		if res.ImplementersUnsure > 0 {
			unsure = fmt.Sprintf(" (%d uncertain)", res.ImplementersUnsure)
		}
		b.line("%s not listed here: %s", plural(n, "implementer")+unsure+" "+map[bool]string{true: "is", false: "are"}[n == 1], ask)
	}
	if len(res.leftOut) > 0 {
		b.line("left out, by file: %s", fileCounts(res.leftOut))
	}
	// Nothing found where it was looked for: name where to look next.
	if res.unread != nil && res.Total == 0 && res.PossibleTotal == 0 {
		b.line("not read, nearest first: %s", strings.Join(res.unread.best, ", "))
	}
	if res.Note != "" {
		for note := range strings.SplitSeq(res.Note, "\n") {
			b.line("%s", note)
		}
	}
	for _, line := range res.Uncommitted {
		b.line("uncommitted: %s", line)
	}
	if n := res.UncommittedTotal - len(res.Uncommitted); n > 0 {
		b.line("(%d more uncommitted lines)", n)
	}
	if res.Stale > 0 {
		b.line("(%d dropped: the uncommitted file no longer holds the name there)", res.Stale)
	}
	seed := res.Seed
	if res.SeedsUsed > 0 {
		seed += fmt.Sprintf(" (%d seeds)", res.SeedsUsed)
	}
	var walked []string
	if res.Depth > 0 {
		walked = append(walked, "depth "+strconv.Itoa(res.Depth))
	}
	if res.ProdOnly {
		walked = append(walked, "tests left out")
	}
	if res.relType != "" && verb != "impact" {
		walked = append(walked, "rel_type "+res.relType)
	}
	if res.Added {
		walked = append(walked, "only in uncommitted files")
	}
	if pathLeftOut {
		walked = append(walked, `":n" = file above`)
	}
	if len(walked) > 0 {
		seed += " (" + strings.Join(walked, ", ") + ")"
	}
	counted := fmt.Sprintf("-- %s of %s: %s%d%s, ", verb, seed, atLeast(res.Partial, "at least "), res.Total, InTests(res.InTests))
	var words []string
	switch {
	case len(res.Rows) < res.Total || res.Cut:
		next := style.limit(every) + " for all"
		switch {
		case res.fullBytes > 0 && res.limited:
			next = fmt.Sprintf("%s for %d, %s", style.tokenBudget(res.fullBytes), res.listed, next)
		case res.fullBytes > 0:
			next = style.tokenBudget(res.fullBytes) + " for all"
		}
		words = append(words, fmt.Sprintf("cut to %d (%s)", len(res.Rows), next))
	}
	if res.Partial {
		word := "cut (traversal budget"
		if n := res.WholeDepth; n > 0 {
			ask := "depth=" + strconv.Itoa(n)
			if style.CLI {
				ask = "--depth " + strconv.Itoa(n)
			}
			word += fmt.Sprintf("; whole to depth %d: %s", n, ask)
		}
		words = append(words, word+")")
	}
	words = append(words, res.openWords(style)...)
	if res.Every {
		counted = fmt.Sprintf("-- %s of %s: every type (none listed), ", verb, seed)
	}
	index := res.indexState()
	uncertain := ""
	if res.Uncertain > 0 {
		uncertain = fmt.Sprintf("; %d uncertain (?)", res.Uncertain)
	}
	if n := len(res.SelfCalls); n > 0 {
		first := res.SelfCalls[0]
		recursion := "; also calls itself at line " + first[strings.LastIndexByte(first, ':')+1:]
		if n > 1 {
			recursion += fmt.Sprintf(" (+%d more)", n-1)
		}
		uncertain = recursion + uncertain
	}
	end := state(words, uncertain, index, style)
	whole := len(words) == 0 && index == indexFresh && !style.literal
	if level := style.deep.level(res, whole); level != "" {
		end += "; " + level
	}
	if whole {
		end += covered(verb, res)
	}
	b.line("%s%s", counted, end)
	return b.String()
}

// covered says what a whole answer looked at, "" when nothing is claimed. An
// answer is whole only when the indexed files that may use the name were
// checked and no file the index left out holds it.
func covered(verb string, res Relations) string {
	said := ""
	switch {
	// The structural note says what is no implementer, not what was left out.
	case res.Every || res.Note != "" && res.Note != structuralNote:
		return ""
	case verb == "callers" && res.Depth < 2:
		said = "every indexed file naming it checked"
	case verb == "callers", verb == "impact":
		said = "every indexed file naming these checked"
	case verb == verbImplementers && res.heirs:
		said = "direct and indirect subclasses, implementers and sub-interfaces"
	case verb == verbImplementers:
		// The others that are ever whole are those of a Go interface.
		said = "embedded method sets counted"
	default:
		return ""
	}
	// Folders such as vendor and build are not indexed, and may hold more.
	if verb == verbImplementers {
		said += " in indexed files"
	}
	switch {
	case !res.ProdOnly:
		said += ", tests included"
	case verb != verbImplementers:
		said = strings.Replace(said, "indexed file", "indexed non-test file", 1)
	}
	return "; " + said
}
