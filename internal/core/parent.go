// A folder that holds indexed repositories and is no indexed project itself
// answers from them: the registry says which lie below it, at query time. The
// total is complete only when every repository below answered complete.
package core

import (
	"context"
	"errors"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/FreePeak/LeanKG/internal/auth"
	"github.com/FreePeak/LeanKG/internal/errs"
	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/portfolioreg"
	"github.com/FreePeak/LeanKG/internal/store"
	"github.com/FreePeak/LeanKG/internal/telemetry"
)

type repoGateKey struct{}

// WithRepoGate makes admit decide which repositories below a parent folder the
// caller is told of, in place of its project grant alone.
func WithRepoGate(ctx context.Context, admit func(dir string) bool) context.Context {
	return context.WithValue(ctx, repoGateKey{}, admit)
}

// Below are the repositories under a folder that the caller may be told of.
type Below struct {
	dir     string
	kind    string // store engine
	opts    Options
	indexed []store.ProjectRecord // below dir, by path
	other   []string              // repositories with no index, relative to dir
	limits  []string              // what the search for them did not read
	limited bool                  // the caller reads some projects only
}

// FindBelow looks up the indexed projects under dir. It reports false when
// there is none the caller may read. The caller has established that dir is no
// indexed project itself. kind is the store engine ("" = the configured one).
func FindBelow(ctx context.Context, dir, kind string, opts Options) (*Below, bool) {
	root, err := portfolioreg.Canonical(dir)
	if err != nil {
		return nil, false
	}
	rows, err := portfolioreg.Projects(ctx, portfolioreg.Options{Engine: kind})
	if err != nil {
		return nil, false // no registry to read: the folder answers for itself
	}
	admit := repoAdmit(ctx, rows)
	b := &Below{dir: root, kind: kind, opts: opts, limited: auth.ProjectLimited(ctx)}
	known := map[string]bool{}
	for _, p := range rows {
		rel, err := filepath.Rel(root, p.Dir)
		rel = filepath.ToSlash(rel)
		// Hidden folders (worktrees) are left out, as the repository search does.
		if err != nil || rel == "." || strings.HasPrefix(rel, ".") || strings.Contains(rel, "/.") {
			continue
		}
		if p.LastIndexed == nil && p.ElementCount == 0 && p.FileCount == 0 || !admit(p.Dir) {
			continue
		}
		if _, err := os.Stat(p.Dir); err != nil {
			continue
		}
		known[p.Dir] = true
		b.indexed = append(b.indexed, p)
	}
	if len(b.indexed) == 0 {
		return nil, false
	}
	slices.SortFunc(b.indexed, func(x, y store.ProjectRecord) int { return strings.Compare(x.Dir, y.Dir) })
	found := index.FindRepos(ctx, root)
	b.limits = found.Limits
	if index.IsRepoFolder(root) {
		b.other = append(b.other, ".")
	}
	for _, rel := range found.Paths {
		abs := filepath.Join(root, filepath.FromSlash(rel))
		if !known[abs] && admit(abs) {
			b.other = append(b.other, rel)
		}
	}
	return b, true
}

// repoAdmit is the access rule of one repository: the transport's gate when it
// set one, else the caller's project grant. An organization's caller is told
// of none without a gate.
func repoAdmit(ctx context.Context, rows []store.ProjectRecord) func(string) bool {
	if gate, ok := ctx.Value(repoGateKey{}).(func(string) bool); ok {
		return gate
	}
	grant, _ := auth.AuthFrom(ctx)
	names := map[string]int{}
	for _, p := range rows {
		names[filepath.Base(p.Dir)]++
	}
	return func(dir string) bool {
		return grant.OrgID == "" && grant.ProjectAllowed(filepath.Base(dir), names[filepath.Base(dir)] > 1)
	}
}

// parentOf is FindBelow for the engine's own folder, when its store holds no index.
func (e *Engine) parentOf(ctx context.Context) (*Below, bool) {
	if e.hosted || e.projectDir == "" {
		return nil, false
	}
	if held, err := store.HoldsIndex(ctx, e.st); err != nil || held {
		return nil, false
	}
	return FindBelow(ctx, e.projectDir, e.st.Engine(), Options{Embedder: e.embedder, Langs: e.langsReg, Fields: e.fields})
}

// oneProject refuses a JSON question about the code in a parent folder of
// repositories: it answers from one store, and the folder's own holds no index,
// so it would read as "nothing found". Only the compact form asks every
// repository below.
func (e *Engine) oneProject(ctx context.Context, action string) error {
	if !Compactable(action) && action != "explain" {
		return nil
	}
	b, ok := e.parentOf(ctx)
	if !ok {
		return e.unlisted(ctx)
	}
	rels := make([]string, len(b.indexed))
	for i, p := range b.indexed {
		rels[i] = b.rel(p)
	}
	hint := "ask one repository by itself: a server or MCP session started with `leankg serve --project <folder>/<repository>`, or --project <folder>/<repository> on the command line"
	if Compactable(action) {
		hint = "send format=compact to ask every repository below, or " + hint
	}
	if len(rels) > 3 {
		rels = append(rels[:3], "...")
	}
	below := strings.Join(rels, ", ")
	return &ParentFolderError{Indexed: below, coded: errs.NewError(errs.InvalidParam,
		"this folder is no indexed project itself and format=json answers one project only; indexed below: "+below, hint)}
}

// ParentFolderError refuses a question that one project answers, asked in a
// folder of repositories. A surface with its own words for the remedy reads
// Indexed; every other one gets the catalog error it wraps.
type ParentFolderError struct {
	Indexed string // some repositories below, for a message
	coded   *errs.Error
}

func (e *ParentFolderError) Error() string { return e.coded.Error() }

func (e *ParentFolderError) Unwrap() error { return e.coded }

// unlisted says why a folder with no index of its own cannot be asked about the
// repositories below it: the registry is one only a run that writes can read.
func (e *Engine) unlisted(ctx context.Context) error {
	if e.hosted || e.projectDir == "" {
		return nil
	}
	if held, err := store.HoldsIndex(ctx, e.st); err != nil || held {
		return nil
	}
	_, err := portfolioreg.Projects(ctx, portfolioreg.Options{Engine: e.st.Engine()})
	if !errors.Is(err, store.ErrOlderLayout) {
		return nil
	}
	return errs.NewError(errs.IndexUnavailable,
		"the project registry has the layout of an older leankg, so no indexed repository can be listed",
		"run `leankg index <dir>` on a repository, or `leankg index --repos <folder>`, then ask again")
}

// rel is the path of a project of b from its folder.
func (b *Below) rel(p store.ProjectRecord) string {
	rel, _ := filepath.Rel(b.dir, p.Dir)
	return filepath.ToSlash(rel)
}

// each asks fn of every indexed repository, one after the other, under the
// portfolio's hot-set cap. It returns those with no index, those that could not
// be read with why, and those beyond the cap.
func (b *Below) each(ctx context.Context, fn func(rel string, child *Engine) error) (unindexed, failed, beyond []string, errs []error) {
	unindexed = slices.Clone(b.other)
	portfolioHotSet.RefreshCap()
	hot, cold := portfolioHotSet.Plan(b.indexed)
	slices.SortFunc(hot, func(x, y store.ProjectRecord) int { return strings.Compare(x.Dir, y.Dir) })
	for _, p := range cold {
		beyond = append(beyond, b.rel(p))
	}
	slices.Sort(beyond)
	for _, p := range hot {
		rel := b.rel(p)
		err := func() error {
			child, closeStore, err := openChild(ctx, portfolioreg.Options{Engine: b.kind}, p.Dir, b.opts)
			if err != nil {
				return err
			}
			defer closeStore()
			held, err := store.HoldsIndex(ctx, child.st)
			if err != nil {
				return err
			}
			if !held {
				unindexed = append(unindexed, rel)
				return nil
			}
			return fn(rel, child)
		}()
		if err != nil {
			why := "could not be read"
			if !b.limited {
				why = err.Error()
			}
			failed, errs = append(failed, rel+" ("+why+")"), append(errs, err)
			continue
		}
		portfolioHotSet.Touch(p.Dir)
	}
	slices.Sort(unindexed)
	return unindexed, failed, beyond, errs
}

// indexCommand is how to index the repositories named.
func (b *Below) indexCommand(names []string, style CompactStyle) string {
	switch {
	case style.CLI && len(names) == 1:
		return "run: leankg index " + ShellQuote(names[0])
	case style.CLI:
		return "run: leankg index --repos ."
	case len(names) == 1:
		return "run import action=repo path=" + filepath.Join(b.dir, filepath.FromSlash(names[0]))
	default:
		return "run import action=repo path=" + b.dir + "/<name> for each"
	}
}

// blockAnswer is one repository's answer before it is placed in the whole.
type blockAnswer struct {
	text, dir string
	raw       map[string]any
	open      bool
	leftOut   int
}

var (
	answerRow    = regexp.MustCompile(`(?m)^[^\s-]\S*:\d`)
	budgetAdvice = regexp.MustCompile(`token_budget=\d+`)
)

// belowRoom is what the lines after the blocks take of the budget.
const belowRoom = 300

// Compact answers req from every repository below, one block for each that has
// a result, then the total state.
func (b *Below) Compact(ctx context.Context, req QueryRequest) (string, map[string]any, error) {
	req.Action = CanonicalAction(req.Action)
	room := req.Style.maxBytes
	if room <= 0 {
		room = compactBudget(req.Action, 0)
	}
	// ask renders one repository's answer within maxBytes (0: whole).
	ask := func(child *Engine, rel string, maxBytes int) (blockAnswer, error) {
		part, a := req, blockAnswer{}
		part.Style.open, part.Style.leftOut, part.Style.maxBytes = &a.open, &a.leftOut, maxBytes
		part.Style.rebuild = b.indexCommand([]string{rel}, req.Style)
		text, raw, err := child.Compact(ctx, part)
		a.text, a.raw, a.dir = text, raw, child.projectDir
		return a, err
	}
	var rels, empty, unsure []string
	blocks := map[string]blockAnswer{}
	asked, stale := 0, false
	open := false
	unindexed, failed, beyond, errs := b.each(ctx, func(rel string, child *Engine) error {
		a, err := ask(child, rel, 0)
		if err != nil {
			return err
		}
		asked++
		missing := strings.Contains(a.text, "\n-- source not available: ")
		open = open || a.open || missing
		if strings.HasPrefix(a.text, "-- not found: ") {
			stale = stale || a.open || missing
			// A miss of an index that may not hold the name says why.
			line, _, _ := strings.Cut(a.text, "\n")
			if at := strings.LastIndex(line, "; index "); at >= 0 {
				unsure = append(unsure, rel+line[at:])
			} else {
				empty = append(empty, rel)
			}
			return nil
		}
		stale = stale || answerIndex(a.raw) != indexFresh || missing
		rels, blocks[rel] = append(rels, rel), a
		return nil
	})
	// The blocks share the budget; the whole answer is what it takes uncut.
	// The lines under the rows of a search are not counted: they only take what
	// the rows of every repository leave.
	size := func(text string) int { return len(text) }
	if isSearchAction(req.Action) {
		size = rowBytes
	}
	need, sizes := belowRoom, make([]int, len(rels))
	for i, rel := range rels {
		sizes[i] = size(blocks[rel].text)
		need += sizes[i]
	}
	if need > room {
		share := map[string]int{}
		for i, n := range shares(sizes, room-belowRoom) {
			share[rels[i]] = n
		}
		b.each(ctx, func(rel string, child *Engine) error {
			whole, ok := blocks[rel]
			if !ok || share[rel] >= size(whole.text) {
				return nil
			}
			// A repository with results shows a row, whatever its share.
			for maxBytes := max(share[rel], 1); ; maxBytes *= 2 {
				a, err := ask(child, rel, maxBytes)
				if err != nil {
					return err
				}
				if answerRow.MatchString(a.text) || maxBytes >= size(whole.text) {
					// The budget that holds the answer is the whole answer's,
					// and the command line has none to raise.
					advice := req.Style.tokenBudget(need)
					if req.Style.CLI {
						advice = "--project " + ShellQuote(rel)
					}
					a.text = budgetAdvice.ReplaceAllLiteralString(a.text, advice)
					blocks[rel], open = a, open || a.open
					return nil
				}
			}
		})
	}
	if isSearchAction(req.Action) {
		left := room - belowRoom
		for _, rel := range rels {
			left -= rowBytes(blocks[rel].text)
		}
		for _, rel := range rels {
			a := blocks[rel]
			a.text = keepUnder(a.text, &left)
			blocks[rel] = a
		}
	}
	var out answerText
	var hits []any
	for _, rel := range rels {
		a := blocks[rel]
		out.line("== %s", rel)
		out.WriteString(underRepo(a.text, rel, a.dir))
		req.Style.leave(a.leftOut)
		for _, h := range hitsOf(a.raw) {
			if file, ok := h["file_path"].(string); ok {
				hits = append(hits, map[string]any{"file_path": path.Join(rel, file)})
			}
		}
	}
	// A request no repository could take (a bad argument) is the caller's error.
	if asked == 0 && len(errs) > 0 && !slices.ContainsFunc(errs, func(err error) bool { return err.Error() != errs[0].Error() }) {
		return "", nil, errs[0]
	}
	if len(empty) > 0 {
		out.line("-- no result in: %s", strings.Join(empty, ", "))
	}
	for _, why := range unsure {
		out.line("-- no result in: %s", why)
	}
	if len(unindexed) > 0 {
		out.line("-- not indexed: %s (%s)", strings.Join(unindexed, ", "), b.indexCommand(unindexed, req.Style))
	}
	if len(failed) > 0 {
		out.line("-- not read: %s", strings.Join(failed, ", "))
	}
	if len(beyond) > 0 {
		out.line("-- not asked: %s (raise %s)", strings.Join(beyond, ", "), portfolioreg.MaxReposEnv)
	}
	for _, limit := range b.limits {
		out.line("-- %s", limit)
	}
	total := asked + len(unindexed) + len(failed) + len(beyond)
	unread := total > asked || len(b.limits) > 0
	open = open || unread
	// A search lists its best hits and claims no state, so its total has none.
	if isSearchAction(req.Action) {
		index := "index fresh"
		if stale || unread {
			index = "index not fresh or not all read"
		}
		if b.limited {
			index += " (only the projects this token reads)"
		}
		out.line("-- %s below; %s", repositories(total), index)
	} else {
		if open {
			req.Style.note(telemetry.MarkNotVerified)
		}
		out.line("-- %s below: %s", repositories(total), b.total(open))
	}
	raw := map[string]any{"freshness": store.FreshnessFresh, "retrieval": map[string]any{"rung": "parent", "reason": repositories(total) + " below"}}
	if open {
		raw["freshness"] = store.FreshnessPossiblyStale
	}
	if len(hits) > 0 {
		raw["hits"] = hits
	}
	return out.String(), raw, nil
}

func repositories(n int) string {
	if n == 1 {
		return "1 repository"
	}
	return strconv.Itoa(n) + " repositories"
}

// total is the state of the whole answer. A caller limited to some projects is
// never told complete: that would speak for repositories it may not know of.
func (b *Below) total(open bool) string {
	switch {
	case b.limited:
		return stateUnverified + " (only the projects this token reads)"
	case open:
		return stateUnverified
	}
	return stateComplete
}

// Status lists the repositories below with their state.
func (b *Below) Status(ctx context.Context, style CompactStyle) map[string]any {
	list := []map[string]any{}
	open := false
	unindexed, failed, beyond, _ := b.each(ctx, func(rel string, child *Engine) error {
		s, err := child.Status(ctx)
		if err != nil {
			return err
		}
		state := indexFresh
		if s["head_sync"] == store.HeadSyncStale || s["freshness"] != store.FreshnessFresh {
			state, open = "stale", true
		}
		entry := map[string]any{"repository": rel, "elements": s["elements"], "files": s["files"]}
		if s[outdatedField] != nil {
			state, open = "index "+indexOutdated+", "+b.indexCommand([]string{rel}, style), true
		}
		entry["state"] = state
		list = append(list, entry)
		return nil
	})
	for _, group := range []struct {
		state string
		names []string
	}{{"not indexed", unindexed}, {"not read", failed}, {"not asked", beyond}} {
		for _, name := range group.names {
			list = append(list, map[string]any{"repository": name, "state": group.state})
			open = true
		}
	}
	out := map[string]any{"contract": ContractVersion, "healthy": len(failed) == 0,
		"note":         "this folder is no indexed project; queries answer from the repositories below it",
		"repositories": list, "state": b.total(open || len(b.limits) > 0)}
	if len(unindexed) > 0 {
		out["index_command"] = b.indexCommand(unindexed, style)
	}
	return out
}

// underRepo writes the paths of a repository's answer as seen from the parent
// folder rel is relative to. Source after " | " and qualified names are left.
func underRepo(text, rel, dir string) string {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		if strings.HasPrefix(line, callsPrefix) {
			continue
		}
		head, source, hasSource := strings.Cut(line, " | ")
		words := strings.Split(head, " ")
		for j, word := range words {
			bare := strings.TrimLeft(word, "(")
			file, at, colon := strings.Cut(bare, ":")
			if file == "" || filepath.IsAbs(file) || colon && (at == "" || at[0] < '0' || at[0] > '9') {
				continue
			}
			// A row starts with its path; a file named elsewhere is checked.
			if !(j == 0 && colon) {
				if info, err := os.Stat(filepath.Join(dir, filepath.FromSlash(file))); err != nil || !info.Mode().IsRegular() {
					continue
				}
			}
			words[j] = word[:len(word)-len(bare)] + rel + "/" + bare
		}
		lines[i] = strings.Join(words, " ")
		if hasSource {
			lines[i] += " | " + source
		}
	}
	return strings.Join(lines, "\n")
}
