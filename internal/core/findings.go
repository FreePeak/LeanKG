package core

// The findings query action turns a git diff into review points. The storybook
// skill reads them from <book>/leankg.findings.json. The field contract is
// quoted from that skill's FINDINGS.md: top-level keys tool, ran, commit,
// checked and findings; each finding has id, where, claim, proof, sev and ask.

import (
	"context"
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/FreePeak/LeanKG/internal/githistory"
	"github.com/FreePeak/LeanKG/internal/gitobj"
	"github.com/FreePeak/LeanKG/internal/graph"
	"github.com/FreePeak/LeanKG/internal/langs"
	"github.com/FreePeak/LeanKG/internal/store"
)

const (
	findingKindImpact   = "impact"
	findingKindUntested = "untested"
	findingKindTested   = "tested"
	findingKindCochange = "cochange"

	// findingHighDependents is the dependent count at which an untested
	// element, or an impact, is raised to med, or untested to high.
	findingHighDependents = 10
	// findingCoChangeMin is the co-change count a partner needs to be reported.
	findingCoChangeMin = 3
	// findingCoChangeMaxPerFile caps the co-change partners reported per file.
	findingCoChangeMaxPerFile = 3
	// findingDefaultLimit caps the findings of one answer when limit is unset.
	findingDefaultLimit = 50
)

// Finding is one review point. The json names are the skill's contract.
type Finding struct {
	ID    string `json:"id"`
	Where string `json:"where"`
	Claim string `json:"claim"`
	Proof string `json:"proof"`
	Sev   string `json:"sev"`
	Ask   string `json:"ask"`
}

// findingFile is one changed file that is not dirty: its new-side hunks, the
// elements those hunks touch and the co-change partners of the file.
type findingFile struct {
	Path     string
	Hunks    []gitobj.LineRange
	Elements []findingElement
	Partners []githistory.Partner
}

// findingElement is an element a hunk touches, with the facts read for it. Clip
// is the element's span inside the first hunk it overlaps. Dependents counts
// its transitive dependents and Callers are its direct callers.
type findingElement struct {
	Element    store.Element
	Clip       gitobj.LineRange
	Dependents int
	Callers    []store.Element
}

// keyedFinding is a finding with the keys it is sorted by.
type keyedFinding struct {
	path string
	line int
	kind string
	f    Finding
}

var nonSlug = regexp.MustCompile(`[^a-z0-9]+`)

// findingSlug makes an id part out of a qualified name or a path.
func findingSlug(s string) string {
	return strings.Trim(nonSlug.ReplaceAllString(strings.ToLower(s), "-"), "-")
}

// clipToHunks returns the part of el's line span inside the first hunk that
// overlaps it. ok is false when no hunk overlaps the element.
func clipToHunks(el store.Element, hunks []gitobj.LineRange) (gitobj.LineRange, bool) {
	end := max(el.LineEnd, el.LineStart)
	for _, h := range hunks {
		start, stop := max(el.LineStart, h.Start), min(end, h.End)
		if start <= stop {
			return gitobj.LineRange{Start: start, End: stop}, true
		}
	}
	return gitobj.LineRange{}, false
}

// formatWhere renders a location as path:line, or path:from-to for a range.
func formatWhere(path string, r gitobj.LineRange) string {
	if r.Start == r.End {
		return fmt.Sprintf("%s:%d", path, r.Start)
	}
	return fmt.Sprintf("%s:%d-%d", path, r.Start, r.End)
}

// buildFindings turns the facts of a diff into review points. changed holds
// every path in the diff, dirty or not, so a co-change partner that is itself
// in the diff is not reported. The result is sorted by path, line, kind and id,
// holds at most limit findings, and is never nil. total is the count before the
// limit was applied.
func buildFindings(files []findingFile, changed map[string]bool, limit int) ([]Finding, int) {
	var keyed []keyedFinding
	for _, f := range files {
		for _, fe := range f.Elements {
			keyed = append(keyed, elementFindings(f.Path, fe)...)
		}
		keyed = append(keyed, cochangeFindings(f, changed)...)
	}
	sort.Slice(keyed, func(i, j int) bool {
		a, b := keyed[i], keyed[j]
		if a.path != b.path {
			return a.path < b.path
		}
		if a.line != b.line {
			return a.line < b.line
		}
		if a.kind != b.kind {
			return a.kind < b.kind
		}
		return a.f.ID < b.f.ID
	})
	uniqueFindingIDs(keyed)
	total := len(keyed)
	if len(keyed) > limit {
		keyed = keyed[:limit]
	}
	out := make([]Finding, 0, len(keyed))
	for _, k := range keyed {
		out = append(out, k.f)
	}
	return out, total
}

// uniqueFindingIDs makes the ids of keyed distinct in their sorted order. The
// first finding with an id keeps it; a later one gets the lowest -N suffix that
// no finding already uses as its own id.
func uniqueFindingIDs(keyed []keyedFinding) {
	original := map[string]bool{}
	for _, k := range keyed {
		original[k.f.ID] = true
	}
	used := map[string]bool{}
	for i := range keyed {
		id := keyed[i].f.ID
		if !used[id] {
			used[id] = true
			continue
		}
		for n := 2; ; n++ {
			cand := fmt.Sprintf("%s-%d", id, n)
			if !used[cand] && !original[cand] {
				used[cand] = true
				keyed[i].f.ID = cand
				break
			}
		}
	}
}

// elementFindings emits the impact, tested and untested findings of one element.
func elementFindings(path string, fe findingElement) []keyedFinding {
	qn := fe.Element.QualifiedName
	where := formatWhere(path, fe.Clip)
	mk := func(kind, sev, claim, proof, ask string) keyedFinding {
		return keyedFinding{path: path, line: fe.Clip.Start, kind: kind, f: Finding{
			ID: kind + "-" + findingSlug(qn), Where: where, Claim: claim, Proof: proof, Sev: sev, Ask: ask,
		}}
	}
	var out []keyedFinding
	if fe.Dependents > 0 {
		sev := "low"
		if fe.Dependents >= findingHighDependents {
			sev = "med"
		}
		out = append(out, mk(findingKindImpact, sev,
			fmt.Sprintf("`%s` has %d dependent(s) in the graph, assumed complete.", qn, fe.Dependents),
			fmt.Sprintf("`leankg query --action impact %s`", qn),
			fmt.Sprintf("Your decision: review these %d dependent(s) before merge, or accept the spread?", fe.Dependents)))
	}
	if isTestPath(path) {
		return out
	}
	if tc, ok := firstTestCaller(fe.Callers); ok {
		out = append(out, mk(findingKindTested, "ok",
			fmt.Sprintf("`%s` has a direct caller in a test file, assumed to exercise it.", qn),
			fmt.Sprintf("`%s:%d` is the test caller", tc.FilePath, tc.LineStart),
			"Your decision: is this test enough coverage for the change, or is more needed?"))
	} else if isFunctionElement(fe.Element) {
		sev := "med"
		if fe.Dependents >= findingHighDependents {
			sev = "high"
		}
		out = append(out, mk(findingKindUntested, sev,
			fmt.Sprintf("`%s` has no direct caller in a test file, assumed untested.", qn),
			fmt.Sprintf("no test caller in the graph; settle with `leankg query --action callers %s`", qn),
			fmt.Sprintf("Your decision: add a test for `%s` before merge, or accept the gap?", qn)))
	}
	return out
}

// cochangeFindings emits one low finding for each of the strongest co-change
// partners of a file: source code only, with enough shared commits, not itself
// in the diff, at most findingCoChangeMaxPerFile of them (count descending, then
// path ascending). It is anchored on the file's first hunk.
func cochangeFindings(f findingFile, changed map[string]bool) []keyedFinding {
	var partners []githistory.Partner
	for _, p := range f.Partners {
		if p.Count >= findingCoChangeMin && !changed[p.Path] && isCoChangeSource(p.Path) {
			partners = append(partners, p)
		}
	}
	sort.Slice(partners, func(i, j int) bool {
		if partners[i].Count != partners[j].Count {
			return partners[i].Count > partners[j].Count
		}
		return partners[i].Path < partners[j].Path
	})
	if len(partners) > findingCoChangeMaxPerFile {
		partners = partners[:findingCoChangeMaxPerFile]
	}
	var out []keyedFinding
	for _, p := range partners {
		first := f.Hunks[0]
		out = append(out, keyedFinding{path: f.Path, line: first.Start, kind: findingKindCochange, f: Finding{
			ID:    findingKindCochange + "-" + findingSlug(f.Path) + "-" + findingSlug(p.Path),
			Where: formatWhere(f.Path, first),
			Claim: fmt.Sprintf("`%s` changed with `%s` in %d commits, assumed related.", f.Path, p.Path, p.Count),
			Proof: fmt.Sprintf("co-change count %d from imported git history; settle with `leankg query --action cochange %s`", p.Count, f.Path),
			Sev:   "low",
			Ask:   fmt.Sprintf("Your decision: should `%s` be reviewed with this change?", p.Path),
		}})
	}
	return out
}

// isCoChangeSource reports whether a co-change partner is source code: a file of
// a registered language other than Markdown, outside testdata directories. Test
// code stays eligible; JSON, YAML and other unregistered files do not.
func isCoChangeSource(p string) bool {
	lang, ok := langs.ExtLanguage(filepath.Ext(p))
	return ok && lang != langs.Markdown && !strings.Contains("/"+p, "/testdata/")
}

// firstTestCaller returns the first caller whose file is test code.
func firstTestCaller(callers []store.Element) (store.Element, bool) {
	for _, c := range callers {
		if isTestPath(c.FilePath) {
			return c, true
		}
	}
	return store.Element{}, false
}

// isFunctionElement reports whether an element is a function or a method.
func isFunctionElement(el store.Element) bool {
	return el.ElementType == "function" || el.ElementType == "method"
}

// findingsArgs are the args of query{action:"findings"}. base is required, head
// defaults to HEAD, and depth bounds the impact walk (graph.DefaultDepth when unset).
type findingsArgs struct {
	envelopeArgs
	Base  string `json:"base"`
	Head  string `json:"head"`
	Depth int    `json:"depth"`
}

// queryFindings answers query{action:"findings"} for the diff base..head. An index
// that was not built from head answers with no findings and guidance to re-import:
// findings are never computed from a tree the index does not mirror.
func (e *Engine) queryFindings(ctx context.Context, req QueryRequest, a findingsArgs) (map[string]any, error) {
	if a.Base == "" {
		return nil, fmt.Errorf("query findings requires args.base (a git ref)")
	}
	if a.Head == "" {
		a.Head = "HEAD"
	}
	root := e.projectRoot()
	commit, ok, err := gitobj.ResolveCommit(ctx, root, a.Head)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("query findings: head %q names no commit", a.Head)
	}
	reason := "findings " + a.Base + ".." + commit
	stored, _, err := store.Head(ctx, e.st)
	if err != nil {
		return nil, err
	}
	if store.CompareHead(stored, commit) != store.HeadSyncMatch {
		indexed := stored
		if indexed == "" {
			indexed = "none recorded"
		}
		out := findingsDocument(commit, "the index does not mirror this commit, so nothing was checked", nil)
		out["guidance"] = fmt.Sprintf("The index does not mirror commit %s (indexed commit: %s). findings answers only for the indexed commit: leave --head unset (HEAD). If HEAD has moved since the last index, run import with action repo on this repository first.", commit, indexed)
		return e.stampProvenance(ctx, out, "graph", reason)
	}

	hunks, err := gitobj.DiffHunks(ctx, root, a.Base, commit)
	if err != nil {
		return nil, err
	}
	dirty, err := gitobj.DirtyPaths(ctx, root)
	if err != nil {
		return nil, err
	}
	dirtySet := map[string]bool{}
	for _, p := range dirty {
		dirtySet[p] = true
	}
	changed := map[string]bool{}
	var files []findingFile
	skipped := 0
	for _, fh := range hunks {
		changed[fh.Path] = true
		if dirtySet[fh.Path] {
			skipped++
			continue
		}
		ff, err := e.findingFileFacts(ctx, fh, a.Depth)
		if err != nil {
			return nil, err
		}
		files = append(files, ff)
	}
	limit := req.Limit
	if limit <= 0 {
		limit = findingDefaultLimit
	}
	imported, err := githistory.Imported(ctx, e.st)
	if err != nil {
		return nil, err
	}
	cochange := "co-change not checked: no git history imported"
	if imported {
		cochange = "co-change checked from imported git history"
	}
	checked := fmt.Sprintf("kinds: impact, untested, tested, cochange; skipped %d dirty file(s) with uncommitted changes; not checked: entry points, env conflicts, calls the graph does not resolve; %s", skipped, cochange)
	found, total := buildFindings(files, changed, limit)
	if total > limit {
		checked += fmt.Sprintf("; showing %d of %d findings (limit %d)", len(found), total, limit)
	}
	out := findingsDocument(commit, checked, found)
	return e.stampProvenance(ctx, out, "graph", reason)
}

// findingsDocument is the answer document. ran is the time of the answer and
// findings is never nil.
func findingsDocument(commit, checked string, findings []Finding) map[string]any {
	if findings == nil {
		findings = []Finding{}
	}
	return map[string]any{
		"tool":     "leankg",
		"ran":      time.Now().UTC().Format(time.RFC3339),
		"commit":   commit,
		"checked":  checked,
		"findings": findings,
	}
}

// findingFileFacts reads the store and the graph for one changed file: the
// elements its hunks touch with their dependents and direct callers, and the
// co-change partners of the file.
func (e *Engine) findingFileFacts(ctx context.Context, fh gitobj.FileHunks, depth int) (findingFile, error) {
	els, err := e.st.ElementsInFile(ctx, fh.Path)
	if err != nil {
		return findingFile{}, err
	}
	ff := findingFile{Path: fh.Path, Hunks: fh.Ranges}
	for _, el := range els {
		clip, ok := clipToHunks(el, fh.Ranges)
		if !ok {
			continue
		}
		hits, _, err := graph.Impact(ctx, impactReads(e.st, []string{el.QualifiedName}, depth), el.QualifiedName, depth)
		if err != nil {
			return findingFile{}, err
		}
		callers, err := e.callerElements(ctx, el.QualifiedName)
		if err != nil {
			return findingFile{}, err
		}
		ff.Elements = append(ff.Elements, findingElement{Element: el, Clip: clip, Dependents: countDependents(hits), Callers: callers})
	}
	partners, err := githistory.CoChange(ctx, e.st, fh.Path, 0)
	if err != nil {
		return findingFile{}, err
	}
	ff.Partners = partners
	return ff, nil
}

// callerElements returns the direct callers of qn as elements, so each carries
// the file and line a finding points at.
func (e *Engine) callerElements(ctx context.Context, qn string) ([]store.Element, error) {
	sites, err := graph.CallSites(ctx, e.st, []string{qn}, true, "calls")
	if err != nil {
		return nil, err
	}
	var out []store.Element
	for _, c := range graph.SiteEnds(sites) {
		els, err := e.st.FindExact(ctx, c)
		if err != nil {
			return nil, err
		}
		out = append(out, els...)
	}
	return out, nil
}

// countDependents counts the nodes an impact walk reached besides its seed.
func countDependents(hits []graph.Hit) int {
	n := 0
	for _, h := range hits {
		if h.Depth > 0 {
			n++
		}
	}
	return n
}
