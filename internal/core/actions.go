package core

// The action registries (CX-43) and the typed args (CX-44). Each registry maps
// an action or command to its handler, one entry per key, next to the handler
// it names. The dispatchers (query, importAction, memoryWrite and MemoryRead in
// core.go, queryMemory below) look the key up and call the handler; none of
// them switches on an action name. A key with no entry is an unknown action and
// keeps the dispatcher's own error text.
//
// Each handler gets its args as a typed struct, decoded once at the registry
// seam by queryAction or importArgs (args.go). The struct names every key the
// action reads, so an unknown key or a wrong-typed value is refused before the
// handler runs.

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/FreePeak/LeanKG/internal/auth"
	"github.com/FreePeak/LeanKG/internal/ccmemory"
	"github.com/FreePeak/LeanKG/internal/docindex"
	"github.com/FreePeak/LeanKG/internal/errs"
	"github.com/FreePeak/LeanKG/internal/flock"
	"github.com/FreePeak/LeanKG/internal/graph"
	"github.com/FreePeak/LeanKG/internal/harnessdocs"
	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/memory"
	"github.com/FreePeak/LeanKG/internal/ontology"
	"github.com/FreePeak/LeanKG/internal/orgknowledge"
	"github.com/FreePeak/LeanKG/internal/prdindex"
	"github.com/FreePeak/LeanKG/internal/session"
	"github.com/FreePeak/LeanKG/internal/sessionlink/claudecode"
	"github.com/FreePeak/LeanKG/internal/store"
)

// actionHandler serves one registered action or command. R is the request
// type of the registry it sits in: QueryRequest or ImportRequest.
type actionHandler[R any] func(e *Engine, ctx context.Context, req R) (map[string]any, error)

// memoryReadHandler serves one read-only memory command (view, snapshot, search).
type memoryReadHandler func(e *Engine, ctx context.Context, path, query string, limit int) (map[string]any, error)

// graphVerb answers one connection verb once the query's seed has resolved.
type graphVerb func(e *Engine, ctx context.Context, req QueryRequest, a graphArgs, seed string, resp map[string]any) (map[string]any, error)

// graphFanVerb answers one connection verb over every seed a bare name resolved to.
type graphFanVerb func(e *Engine, ctx context.Context, req QueryRequest, a graphArgs, seeds []string, resp map[string]any) (map[string]any, error)

// deprecatedSubCommandNote is the response note for a caller that still sends
// the old `cmd` key for a sub-command (CX-44: `command` is the canonical key).
const deprecatedSubCommandNote = "args.cmd is deprecated; send args.command"

// queryAction binds a handler that reads typed args: the args decode once,
// here, and the handler receives them. An unknown key or a wrong type is
// refused before the handler runs.
func queryAction[A any](h func(*Engine, context.Context, QueryRequest, A) (map[string]any, error)) actionHandler[QueryRequest] {
	noteArgNames[A]()
	return func(e *Engine, ctx context.Context, req QueryRequest) (map[string]any, error) {
		a, err := decodeArgs[A](req.Args)
		if err != nil {
			return nil, err
		}
		return h(e, ctx, req, a)
	}
}

// queryArgNames holds every args key some query action reads, so that one sent
// at the top level can be told where it belongs.
var queryArgNames sync.Map

func noteArgNames[A any]() {
	fields := map[string]reflect.Value{}
	collectArgFields(reflect.ValueOf(new(A)).Elem(), fields)
	for name := range fields {
		queryArgNames.Store(name, true)
	}
}

// envelopeOnly binds an action that reads no args beyond the envelope; any
// other key is refused.
func envelopeOnly(h func(*Engine, context.Context, QueryRequest) (map[string]any, error)) actionHandler[QueryRequest] {
	return queryAction(func(e *Engine, ctx context.Context, req QueryRequest, _ envelopeArgs) (map[string]any, error) {
		return h(e, ctx, req)
	})
}

// importArgs binds an import handler that reads typed args.
func importArgs[A any](h func(*Engine, context.Context, ImportRequest, A) (map[string]any, error)) actionHandler[ImportRequest] {
	return func(e *Engine, ctx context.Context, req ImportRequest) (map[string]any, error) {
		a, err := decodeArgs[A](req.Args)
		if err != nil {
			return nil, err
		}
		return h(e, ctx, req, a)
	}
}

// importNoArgs binds an import handler that takes no args; any key is refused.
func importNoArgs(h func(*Engine, context.Context, ImportRequest) (map[string]any, error)) actionHandler[ImportRequest] {
	return importArgs(func(e *Engine, ctx context.Context, req ImportRequest, _ noArgs) (map[string]any, error) {
		return h(e, ctx, req)
	})
}

// queryActions is the query tool's registry. "" and "search" are the L0-L3
// ladder router; exact, fuzzy and semantic pin one rung. It is filled in init
// rather than declared with a literal: the portfolio verb reaches Query, which
// reaches this map, and a package-level initializer cannot refer to that cycle.
var queryActions map[string]actionHandler[QueryRequest]

func init() {
	noteArgNames[queryMemoryArgs]()
	queryActions = map[string]actionHandler[QueryRequest]{
		"":                queryAction((*Engine).queryLadder),
		"search":          queryAction((*Engine).queryLadder),
		"exact":           queryAction((*Engine).queryExact),
		"element":         queryAction((*Engine).queryExact),
		"fuzzy":           queryAction((*Engine).queryFuzzy),
		"semantic":        queryAction((*Engine).querySemantic),
		"impact":          graphQuery((*Engine).graphImpact),
		"path":            graphQuery((*Engine).graphPath),
		"callers":         graphFanQuery((*Engine).graphCallers),
		"callees":         graphFanQuery((*Engine).graphCallees),
		"implementers":    graphFanQuery((*Engine).graphImplementers),
		"context":         graphQuery((*Engine).graphContext),
		"explain":         graphQuery((*Engine).graphExplain),
		"memory":          queryMemoryAction,
		"ontology":        queryAction((*Engine).queryOntology),
		"compress":        queryAction((*Engine).queryCompress),
		"languages":       envelopeOnly((*Engine).queryLanguages),
		"lsp":             queryAction((*Engine).queryLSP),
		"pattern":         queryAction((*Engine).queryPattern),
		"session":         queryAction((*Engine).querySession),
		"prd":             envelopeOnly((*Engine).queryPRD),
		"incidents":       queryAction((*Engine).queryIncidents),
		"env_conflicts":   queryAction((*Engine).queryEnvConflicts),
		"service_context": queryAction((*Engine).queryServiceContext),
		"history":         queryAction((*Engine).gitHistoryQuery),
		"cochange":        queryAction((*Engine).gitHistoryQuery),
		"churn":           queryAction((*Engine).gitHistoryQuery),
		"findings":        queryAction((*Engine).queryFindings),
		"entrypoints":     queryAction((*Engine).queryEntrypoints),
		"portfolio":       queryAction((*Engine).portfolioQuery),
	}
}

// importActions is the import tool's registry. "" is the missing-action refusal.
var importActions = map[string]actionHandler[ImportRequest]{
	"":         importMissingAction,
	"git":      importArgs((*Engine).gitImport),
	"docs":     importNoArgs((*Engine).importDocs),
	"prd":      importArgs((*Engine).importPRD),
	"repo":     importNoArgs((*Engine).importIndex),
	"dir":      importNoArgs((*Engine).importIndex),
	"memory":   importArgs((*Engine).memoryWrite),
	"session":  importArgs((*Engine).sessionWrite),
	"read":     importArgs(importCompressRead),
	"ontology": importNoArgs((*Engine).importOntology),
}

// memoryWriteHandler serves one import{action:"memory"} command.
type memoryWriteHandler func(e *Engine, ctx context.Context, req ImportRequest, a memoryArgs) (map[string]any, error)

// memoryWriteCommands is the import{action:"memory"} sub-command registry.
var memoryWriteCommands = map[string]memoryWriteHandler{
	"session_retain": (*Engine).memSessionRetain,
	// The keys stay literals (the registry guards read them from source);
	// ccmemory.IsWriteCommand names the same three.
	"remember":  (*Engine).memCentralWrite,
	"forget":    (*Engine).memCentralWrite,
	"supersede": (*Engine).memCentralWrite,
	"create":    (*Engine).memCreate,
	"str_replace": memFileEdit(func(e *Engine, ctx context.Context, a memoryArgs) error {
		return e.mem.StrReplace(ctx, a.Path, a.Old, a.New)
	}),
	"insert": memFileEdit(func(e *Engine, ctx context.Context, a memoryArgs) error {
		return e.mem.Insert(ctx, a.Path, a.Content, a.InsertLine)
	}),
	"delete":          memFileEdit(func(e *Engine, ctx context.Context, a memoryArgs) error { return e.mem.Delete(ctx, a.Path) }),
	"delete_document": (*Engine).memDeleteDocument,
	"rename": memFileEdit(func(e *Engine, ctx context.Context, a memoryArgs) error {
		return e.mem.Rename(ctx, a.Path, a.NewPath)
	}),
	"add": memFileEdit(func(e *Engine, ctx context.Context, a memoryArgs) error { return e.mem.Add(ctx, a.File, a.Text) }),
	"replace": memFileEdit(func(e *Engine, ctx context.Context, a memoryArgs) error {
		return e.mem.Replace(ctx, a.File, a.Old, a.New)
	}),
	"remove": memFileEdit(func(e *Engine, ctx context.Context, a memoryArgs) error {
		return e.mem.Remove(ctx, a.File, a.Text)
	}),
}

// queryMemoryHandler serves one query{action:"memory"} sub-command.
type queryMemoryHandler func(e *Engine, ctx context.Context, req QueryRequest, a queryMemoryArgs) (map[string]any, error)

// queryMemoryCommands is the query{action:"memory"} sub-command registry.
var queryMemoryCommands = map[string]queryMemoryHandler{
	"session_recall": (*Engine).querySessionMemory,
	"memories":       (*Engine).querySessionMemory,
	"view":           (*Engine).queryMemoryView,
	"snapshot":       (*Engine).queryMemorySnapshot,
	"search":         (*Engine).queryMemorySearch,
	// The key stays a literal: the registry guards read keys from source. It is
	// pinned to ccmemory.RecallCommand by TestAgentRecallCommandIsRegistered.
	"agent_recall": (*Engine).queryAgentRecall,
	// harnessdocs.SearchCommand, a literal for the same reason.
	"harness_search": (*Engine).queryHarnessSearch,
	"":               (*Engine).queryMemorySearch,
}

// memoryReadCommands serves the read-only memory commands MemoryRead answers.
var memoryReadCommands = map[string]memoryReadHandler{
	"view":     (*Engine).readMemoryView,
	"snapshot": (*Engine).readMemorySnapshot,
	"search":   (*Engine).readMemorySearch,
}

// searchScope is the envelope every search, rung and graph action shares.
type searchScope struct {
	resp   map[string]any
	limit  int
	els    int
	keep   store.ElementFilter
	lookup string // the text the keyword and semantic rungs search, in full
	exact  string // the text the L1 rung matches: git:commit:<sha> for a full SHA
	sha    string // the lower-case commit reference, "" when the query is not one
}

// searchPrelude validates the query text and builds the shared envelope: the
// limit, the freshness of the element count and the population rule.
func (e *Engine) searchPrelude(ctx context.Context, req QueryRequest, env envelopeArgs) (searchScope, error) {
	if req.Query == "" {
		return searchScope{}, missing("query requires query text", "send query: the search text or a symbol")
	}
	limit := req.Limit
	if limit <= 0 {
		limit = 10
	}
	resp := map[string]any{"query": req.Query, "limit": limit}
	els, err := e.st.ElementPresence(ctx)
	if err != nil {
		// A store that cannot count is an error, not an empty index: the
		// ladder would otherwise answer "no elements indexed" (CX-45).
		return searchScope{}, err
	}
	e.stampFreshness(ctx, resp, els)
	// One population rule for every rung: the caller's scope, and git history
	// rows hidden unless args.include_git is set (see searchKeep). A commit
	// reference admits them for its own lookup. The rules are store-side
	// predicates on the semantic rung too.
	scope, _, err := scopePredicate(env.Scope)
	if err != nil {
		return searchScope{}, err
	}
	sha, isCommit := e.queryCommitRef(ctx, req.Query)
	keep := searchKeep(env.IncludeGit || isCommit).Merge(scope)
	if req.wholeRanking {
		resp[wholeRanking] = true
	}
	s := searchScope{resp: resp, limit: limit, els: els, keep: keep, lookup: req.Query, exact: req.Query}
	if isCommit {
		s.sha = sha
		if len(sha) == 40 {
			s.exact = commitQNPrefix + sha
		}
	}
	return s, nil
}

func (e *Engine) queryExact(ctx context.Context, req QueryRequest, env envelopeArgs) (map[string]any, error) {
	s, err := e.searchPrelude(ctx, req, env)
	if err != nil {
		return nil, err
	}
	return e.rungExact(ctx, s.exact, s.limit, s.resp, true, s.keep)
}

func (e *Engine) queryFuzzy(ctx context.Context, req QueryRequest, env envelopeArgs) (map[string]any, error) {
	s, err := e.searchPrelude(ctx, req, env)
	if err != nil {
		return nil, err
	}
	return e.rungFuzzy(ctx, s.lookup, s.limit, s.resp, true, s.keep, s.sha)
}

func (e *Engine) querySemantic(ctx context.Context, req QueryRequest, env envelopeArgs) (map[string]any, error) {
	s, err := e.searchPrelude(ctx, req, env)
	if err != nil {
		return nil, err
	}
	return e.rungSemantic(ctx, s.lookup, s.limit, s.resp, true, s.keep, env, s.sha)
}

// queryLadder is the ladder router: L0 cold, then L1 exact, L2 fuzzy, L3
// semantic, with the prose route. No ontology score switches a rung off.
func (e *Engine) queryLadder(ctx context.Context, req QueryRequest, env envelopeArgs) (map[string]any, error) {
	s, err := e.searchPrelude(ctx, req, env)
	if err != nil {
		return nil, err
	}
	resp, limit, els, keep, lookup := s.resp, s.limit, s.els, s.keep, s.lookup
	exact, sha := s.exact, s.sha
	// One check per rung boundary: a rung that misses falls through to the
	// next one, so cancellation is checked here instead.
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// Ladder router: L0 cold → L1 exact → L2 fuzzy → L3 semantic.
	if els == 0 {
		resp["retrieval"] = map[string]any{"rung": "L0", "reason": "no elements indexed"}
		resp["hits"] = []any{}
		resp["guidance"] = "Index a repository first: leankg import <dir> or tool import {action:\"repo\", path:...}"
		return resp, nil
	}
	// A store error ends the ladder: it is not a miss to fall through (CX-45).
	if _, err := e.rungExact(ctx, exact, limit, resp, false, keep); err != nil {
		return nil, err
	} else if len(hitsOf(resp)) > 0 {
		resp["retrieval"] = map[string]any{"rung": "L1", "reason": "exact identifier match"}
		return resp, nil
	}
	// RS-12: a prose question goes to the hybrid L3 rung (keyword + vector
	// fused) whenever a query embedder is wired. The keyword rung ORs every
	// term, so it is never empty for prose and the ladder used to stop there:
	// 16 of 16 natural-language questions were answered by keyword alone.
	// Identifier-shaped queries keep L1 → L2 → L3.
	if e.embedder != nil && isProse(req.Query) {
		delete(resp, "guidance")
		return e.withEmptyHint(e.rungSemantic(ctx, lookup, limit, resp, true, keep, env, sha))
	}
	// pin=true: the rung knows which keyword arm served the hits, so it owns
	// the reason (an L2 miss is overwritten by L3 below, which always sets one).
	if _, err := e.rungFuzzy(ctx, lookup, limit, resp, true, keep, sha); err != nil {
		return nil, err
	} else if len(hitsOf(resp)) > 0 {
		return resp, nil
	}
	// The empty L2 pass above left "No keyword match…" guidance; L3 sets its
	// own (an outage reads as an outage, not as a phrasing problem — RS-15).
	delete(resp, "guidance")
	return e.withEmptyHint(e.rungSemantic(ctx, lookup, limit, resp, true, keep, env, sha))
}

// graphArgs are the args of the connection verbs: depth (impact and path) and
// to (path). Both are optional; depth stays nil when the caller did not send it,
// because each verb has its own default. rel_type is read by callers and
// callees only (an explicit relationship filter for the sites).
type graphArgs struct {
	envelopeArgs
	Depth   *int   `json:"depth"`
	To      string `json:"to"`
	RelType string `json:"rel_type"`
	// Mode "full" reads every script file that may hold the name.
	Mode string `json:"mode"`
}

// scanned is ctx as args.mode asks the sources to be searched.
func (a graphArgs) scanned(ctx context.Context) (context.Context, error) {
	switch a.Mode {
	case "":
		return ctx, nil
	case "full":
		return withFullScan(ctx), nil
	}
	return ctx, invalidParam("args.mode", `"full"`)
}

// graphQuery adapts a connection verb to the registry: the shared envelope,
// then the seed resolution every verb needs, then the verb itself. The verb
// answers for the first seed only, so a bare name with several callables says
// which ones it did not walk. Every verb echoes args.scope; a verb that does
// not filter by it says so with scope_applied false (graphCallSites and
// graphImpact set it true).
func graphQuery(verb graphVerb) actionHandler[QueryRequest] {
	return graphFanQuery(func(e *Engine, ctx context.Context, req QueryRequest, a graphArgs, seeds []string, resp map[string]any) (map[string]any, error) {
		out, err := verb(e, ctx, req, a, seeds[0], resp)
		if err != nil {
			return out, err
		}
		var notes []string
		if len(seeds) > 1 {
			notes = append(notes, fmt.Sprintf("The name %q resolves to %d symbols; this answer is for %s only. Ignored: %s. Pass a qualified name to answer for another.", req.Query, len(seeds), seeds[0], strings.Join(seeds[1:], ", ")))
		}
		withGuidance(out, notes)
		if _, ok := out["scope_applied"]; !ok {
			_, name, err := scopePredicate(a.Scope)
			if err != nil {
				return nil, err
			}
			out["scope"] = name
			out["scope_applied"] = false
		}
		return out, nil
	})
}

// withGuidance puts notes ahead of the guidance an answer already has.
func withGuidance(resp map[string]any, notes []string) {
	if len(notes) == 0 {
		return
	}
	if prev, _ := resp["guidance"].(string); prev != "" {
		notes = append(notes, prev)
	}
	resp["guidance"] = strings.Join(notes, " ")
}

// graphFanQuery is graphQuery for a verb that walks every resolved seed.
func graphFanQuery(verb graphFanVerb) actionHandler[QueryRequest] {
	return queryAction(func(e *Engine, ctx context.Context, req QueryRequest, a graphArgs) (map[string]any, error) {
		if IsRelationVerb(req.Action) || req.Action == "context" {
			if err := needSymbol(req.Action, req.Query); err != nil {
				return nil, err
			}
		}
		ctx, err := a.scanned(ctx)
		if err != nil {
			return nil, err
		}
		if err := checkRelType(a.RelType); err != nil {
			return nil, err
		}
		s, err := e.searchPrelude(ctx, req, a.envelopeArgs)
		if err != nil {
			return nil, err
		}
		seeds, aliased, truncated, err := e.resolveGraphSeeds(ctx, req.Query)
		if err != nil {
			return nil, err
		}
		if other, err := e.unindexedSpelling(ctx, req.Query, seeds); err != nil {
			return nil, err
		} else if other {
			switch key := CanonicalAction(req.Action); key {
			case "callers", "callees", verbImplementers:
				return e.graphUnknownSeed(ctx, req, []string{req.Query}, key, s.resp)
			}
			return e.graphUnresolved(ctx, s.resp, req, "seed", req.Query)
		}
		if seeds[0] != req.Query {
			s.resp["resolved_query"] = seeds[0]
		}
		if aliased {
			s.resp["resolved_from"] = req.Query
		}
		out, err := verb(e, ctx, req, a, seeds, s.resp)
		if err != nil {
			return out, err
		}
		var notes []string
		if otherSpelling(req.Query, seeds) {
			notes = append(notes, spellingNote(req.Query, strings.Join(seeds[:min(len(seeds), graphSeedLead)], ", "))+".")
		}
		if len(seeds) >= 2 {
			notes = append(notes, fmt.Sprintf("%d different symbols are named %q and their answers are merged here (%s); pass one qualified name for one of them.", len(seeds), req.Query, strings.Join(seeds[:min(len(seeds), graphSeedLead)], ", ")))
		}
		if truncated {
			out["seeds_truncated"] = true
			notes = append(notes, fmt.Sprintf("The name %q matched %d or more elements, the most the store returns for one name, so the seeds are a partial set; pass a qualified name for the full answer.", req.Query, graph.StoreFindExactLimit))
		}
		withGuidance(out, notes)
		return e.stampProvenance(ctx, out, "graph", fmt.Sprintf("%s from seed %s", req.Action, seeds[0]))
	})
}

// addPossible reports the unresolved sites of an answer, when there are any.
// lines is the lines its rows hold, listed or not.
func (e *Engine) addPossible(resp map[string]any, key string, missed unresolvedSites, limit, lines int) {
	if missed.Note != "" {
		resp["external"] = missed.Note
	}
	var sites []string
	if missed.Total > 0 {
		sites = e.listed(&missed, limit, min(limit, lines), false)
	}
	left := []string{missed.Unsearched}
	if u := missed.Unread; u != nil {
		line := u.words() + " (args.mode=full reads them)"
		if missed.Total == 0 && lines == 0 {
			line += "; nearest first: " + strings.Join(u.best, ", ")
		}
		left = append(left, line)
	}
	if text := joinLines(left); text != "" {
		resp["not_searched"] = text
	}
	if missed.Total == 0 {
		return
	}
	resp[key], resp["possible_total"] = sites, missed.Total
	note := missed.note()
	if left := missed.Total - len(sites); left > 0 {
		note += " " + sitesLeft(left, missed.far, sites, fmt.Sprintf("limit=%d", everyLimit(lines, missed.Total)))
	}
	if missed.AtLeast {
		resp["truncated"] = true // possible_total is a lower bound
	}
	withGuidance(resp, []string{note})
}

// graphDone stamps the verb name on a finished graph answer.
func graphDone(resp map[string]any, req QueryRequest) (map[string]any, error) {
	resp["action"] = req.Action
	return resp, nil
}

// graphUnresolved is the answer for an unresolvable end of the walk: name WHICH
// end was not found, quote it, and give the one step that fixes it. That is
// what lets an agent tell a typo from a verb that is misconfigured. The value
// is the string the lookup was given, not the verb.
//
// An unresolvable end is an ANSWER, never graph.ErrUnknownNode: that error
// reached the agent as a failed tool call reading `graph: unknown node`,
// naming neither the verb nor the seed nor a next step, and it made the same
// typo look like a broken verb.
func (e *Engine) graphUnresolved(ctx context.Context, resp map[string]any, req QueryRequest, what, value string) (map[string]any, error) {
	names, err := e.didYouMean(ctx, value)
	if err != nil {
		return nil, err
	}
	resp["did_you_mean"] = names
	resp["hits"] = []any{}
	resp["reachable"] = false
	resp["guidance"] = fmt.Sprintf(
		"No indexed element matches the %s %q; resolve it with query (action empty) to a qualified_name, then retry %s with that exact QN.",
		what, value, req.Action)
	truth, err := e.whatExists(ctx, value)
	if err != nil {
		return nil, err
	}
	if truth != "" {
		resp["guidance"] = truth + "."
	}
	return graphDone(resp, req)
}

func (e *Engine) graphImpact(ctx context.Context, req QueryRequest, a graphArgs, seed string, resp map[string]any) (map[string]any, error) {
	// depth comes from args.depth (Rust --depth parity); limit is a
	// result-count concept, not a traversal depth.
	depth := 2
	if a.Depth != nil {
		depth = *a.Depth
	}
	file, seeds, err := e.fileSeeds(ctx, req.Query)
	if err != nil {
		return nil, err
	}
	if file == "" {
		seeds = []string{seed}
	}
	hits, bounds, err := graph.ImpactFrom(ctx, impactReads(e.graphReads(), seeds, depth), seeds, depth, nil)
	if errors.Is(err, graph.ErrUnknownNode) && e.looksLikeFile(req.Query) {
		resp["hits"], resp["resolved"], resp["reachable"] = []any{}, false, false
		resp["guidance"] = fmt.Sprintf("%s: %s. Index it (import action=repo) or check the path.", ErrFileNotIndexed, req.Query)
		if truth, err := e.whatExists(ctx, req.Query); err != nil {
			return nil, err
		} else if truth != "" {
			resp["guidance"] = truth + "."
		}
		return graphDone(resp, req)
	}
	if errors.Is(err, graph.ErrUnknownNode) && e.answeredFromChanges(ctx, resp, seed, "impact") {
		return graphDone(resp, req)
	}
	if errors.Is(err, graph.ErrUnknownNode) {
		return e.graphUnresolved(ctx, resp, req, "seed", req.Query)
	}
	if err != nil {
		return nil, err
	}
	keep, scope, err := graphScope(a.Scope)
	if err != nil {
		return nil, err
	}
	missed, err := e.impactPossible(ctx, hits, bounds, keep)
	if err != nil {
		return nil, err
	}
	if file == "" {
		if missed.Note, _, err = e.seedNote(ctx, e.graphReads(), seed); err != nil {
			return nil, err
		}
		p := e.pendingFor(ctx, e.changedFiles(ctx), seed)
		stale := len(hits)
		hits = slices.DeleteFunc(hits, func(h graph.Hit) bool { return h.Depth == 1 && p.stale(fileOfQN(h.QN)) })
		stale -= len(hits)
		have := map[string]bool{}
		for _, site := range missed.Sites {
			have[site] = true
		}
		if len(p.lines) > 0 {
			if err := e.callLines(ctx, p, seed, have); err != nil {
				return nil, err
			}
		}
		uncommittedAnswer(resp, p, have, keep, stale)
	}
	rows := req.Limit
	if rows <= 0 {
		rows = graphCallerLimit
	}
	if file != "" {
		// The count stands for the seeds: listing them would spend the budget
		// on the file the caller already named.
		resp["file"], resp["seeds_used"] = file, len(seeds)
		hits = slices.DeleteFunc(hits, func(h graph.Hit) bool { return h.Depth == 0 })
	}
	kept := make([]graph.Hit, 0, len(hits))
	for _, h := range hits {
		if file, _, _ := strings.Cut(h.QN, "::"); keep(file) {
			kept = append(kept, h)
		}
	}
	resp["scope"] = scope
	resp["scope_applied"] = true
	resp["filtered_out"] = len(hits) - len(kept)
	hits = kept
	// The rows are the dependents: a seed is none.
	lines := 0
	for _, h := range hits {
		if h.Depth > 0 {
			lines++
		}
	}
	e.addPossible(resp, "possible_callers", missed, rows, lines)
	// The result carries the VERB's name, like every other graph verb:
	// impact under `hits` was the same key the search ladder uses, and
	// these are different shapes (qualified_name + depth, not elements),
	// so the plausible reading of a 21-entry `hits` was "21 elements
	// matched a text query" when it meant "21 nodes depend on this". The
	// alias stays so an agent that learned `hits` is not broken.
	resp["impact"] = hits
	resp["hits"] = hits
	dependents := make([]string, 0, len(hits))
	for _, h := range hits {
		if h.Depth > 0 {
			dependents = append(dependents, h.QN)
		}
	}
	outer, err := e.enclosingNames(ctx, dependents)
	if err != nil {
		return nil, err
	}
	if len(outer) > 0 {
		resp["enclosing"] = outer
	}
	markBounds(resp, bounds)
	return graphDone(resp, req)
}

var errPathNeedsTo = missing("query path requires args.to (target qualified name)", "send args.to: the symbol the path ends at")

func (e *Engine) graphPath(ctx context.Context, req QueryRequest, a graphArgs, seed string, resp map[string]any) (map[string]any, error) {
	toRaw := a.To
	if toRaw == "" {
		return nil, errPathNeedsTo
	}
	tos, _, _, err := e.resolveGraphSeeds(ctx, toRaw)
	if err != nil {
		return nil, err
	}
	if other, err := e.unindexedSpelling(ctx, toRaw, tos); err != nil {
		return nil, err
	} else if other {
		return e.graphUnresolved(ctx, resp, req, "to (args.to)", toRaw)
	}
	to := tos[0]
	if to != toRaw {
		resp["resolved_to"] = to
	}
	if otherSpelling(toRaw, tos[:1]) {
		defer func() { withGuidance(resp, []string{spellingNote(toRaw, to) + "."}) }()
	}
	// maxDepth comes from args.depth (default 2) — Limit is a result
	// count, not a traversal bound; paths are a single answer anyway.
	maxDepth := 0 // graph default
	if a.Depth != nil {
		maxDepth = *a.Depth
	}
	path, bounds, err := graph.ShortestPath(ctx, e.st, seed, to, maxDepth)
	if errors.Is(err, graph.ErrUnknownNode) {
		// Name the end that is unknown: "graph: unknown node" left the
		// caller guessing which of from/to to fix. And answer, rather
		// than fail: the end that does not resolve is a fact the caller
		// can act on.
		for _, end := range []struct{ label, qn string }{{"from (query)", seed}, {"to (args.to)", to}} {
			els, ferr := e.st.FindExact(ctx, end.qn)
			if ferr != nil {
				return nil, ferr
			}
			if len(els) == 0 {
				return e.graphUnresolved(ctx, resp, req, end.label, end.qn)
			}
		}
	}
	if err != nil {
		return nil, err
	}
	markBounds(resp, bounds)
	switch {
	case path != nil:
		resp["path"] = path
		resp["reachable"] = true
	case bounds.Truncated:
		// The walk stopped at the node budget: the answer is unknown, so
		// reachable is left out rather than reported as false.
		resp["path"] = []string{}
		resp["guidance"] = "Search stopped at the node budget before the two ends met; the answer is unknown, not unreachable. Name a symbol between them and ask both halves."
	default:
		resp["path"] = []string{}
		resp["reachable"] = false
		resp["guidance"] = fmt.Sprintf("No call path from %s to %s within depth %d; raise args.depth, or confirm both ends with query (action empty).", seed, to, bounds.Depth)
		reverse, _, err := graph.ShortestPath(ctx, e.st, to, seed, maxDepth)
		if err != nil {
			return nil, err
		}
		if reverse != nil {
			resp["reverse_path"] = reverse
			resp["guidance"] = fmt.Sprintf("No call path from %s to %s; only the reverse exists: %s reaches %s (reverse_path).", seed, to, to, seed)
		}
	}
	return graphDone(resp, req)
}

func (e *Engine) graphCallers(ctx context.Context, req QueryRequest, a graphArgs, seeds []string, resp map[string]any) (map[string]any, error) {
	return e.graphCallSites(ctx, req, a, seeds, true, "callers", resp)
}

func (e *Engine) graphCallees(ctx context.Context, req QueryRequest, a graphArgs, seeds []string, resp map[string]any) (map[string]any, error) {
	return e.graphCallSites(ctx, req, a, seeds, false, "callees", resp)
}

// graphImplementers is the implements rows of the callers answer on their own.
func (e *Engine) graphImplementers(ctx context.Context, req QueryRequest, a graphArgs, seeds []string, resp map[string]any) (map[string]any, error) {
	resolved, err := e.seedsResolved(ctx, seeds)
	if err != nil {
		return nil, err
	}
	if !resolved {
		return e.graphUnknownSeed(ctx, req, seeds, verbImplementers, resp)
	}
	keep, scope, err := graphScope(a.Scope)
	if err != nil {
		return nil, err
	}
	limit := graphSiteLimit
	if req.Limit > 0 {
		limit = req.Limit
	}
	reads := e.graphReads()
	names, sites, notes := []string{}, []string{}, []string{}
	total := 0
	for _, qn := range seeds {
		seed, _, err := elementByQN(ctx, reads, qn)
		if err != nil {
			return nil, err
		}
		rows, impls, truncated, err := e.implementerRows(ctx, reads, seed, qn)
		if err != nil {
			return nil, err
		}
		note, _, err := e.implementersNote(ctx, reads, seed, impls)
		if err != nil {
			return nil, err
		}
		if note != "" {
			notes = append(notes, note+".")
		}
		if truncated {
			resp["truncated"] = true
		}
		for _, r := range rows {
			if !keep(r.File) || slices.Contains(names, r.Symbol) {
				continue
			}
			if total++; total > limit {
				resp["truncated"] = true
				continue
			}
			site := r.Symbol
			if len(r.Lines) > 0 {
				src, err := reads.lineAt(ctx, r.File, r.Lines[0])
				if err != nil {
					return nil, err
				}
				site = fmt.Sprintf("%s:%d %s | %s", r.File, r.Lines[0], r.Symbol, src)
			}
			names, sites = append(names, r.Symbol), append(sites, site)
		}
	}
	resp["seeds"], resp["resolved"] = seeds, true
	resp["scope"], resp["scope_applied"] = scope, true
	resp[verbImplementers], resp["sites"], resp["total"] = names, sites, total
	withGuidance(resp, notes)
	return graphDone(resp, req)
}

// graphSiteLimit is the default cap on the sites a caller or callee answer
// lists. An explicit top-level limit replaces it. total_sites counts every site
// found, so a cut answer says how much it left out.
const graphSiteLimit = 50

// graphCallerLimit caps the caller names a callers or callees answer lists, and
// callers_truncated says when it cut. The sites are capped separately.
const graphCallerLimit = 200

// graphSeedLead is how many seeds the guidance names, by caller count, when a
// bare name resolves to more seeds than this.
const graphSeedLead = 3

// graphCallSites answers callers (incoming) or callees (outgoing) over every
// seed. An unknown seed is an answer with resolved=false and did_you_mean. A
// known one lists the names under key, the seeds walked with their caller
// counts, and one "<file>:<line> <qn> <confidence>" line per call site. Sites
// list production callers before test callers and are capped at graphSiteLimit
// (or the caller's limit); total_sites and truncated say what the cap left out.
//
// A caller walk of an interface spec also walks the implementers and the
// sharing specs it dispatches through (graph.ExpandSpecSeeds); seeds reports
// that expanded set. args.scope drops the sites whose file the scope excludes
// (graphScope); filtered_out counts them.
func (e *Engine) graphCallSites(ctx context.Context, req QueryRequest, a graphArgs, seeds []string, incoming bool, key string, resp map[string]any) (map[string]any, error) {
	depth := 1
	if a.Depth != nil {
		depth = min(*a.Depth, graph.MaxDepth)
	}
	if !incoming && depth > 1 {
		return nil, errCalleeDepth
	}
	resolved, err := e.seedsResolved(ctx, seeds)
	if err != nil {
		return nil, err
	}
	if !resolved && incoming && e.answeredFromChanges(ctx, resp, seeds[0], key) {
		return graphDone(resp, req)
	}
	if !resolved {
		return e.graphUnknownSeed(ctx, req, seeds, key, resp)
	}
	keep, scope, err := graphScope(a.Scope)
	if err != nil {
		return nil, err
	}
	walk, bySeed, expandTruncated, err := e.walkSites(ctx, seeds, incoming, a.RelType)
	if err != nil {
		return nil, err
	}
	if expandTruncated {
		resp["seeds_truncated"] = true
	}
	var p pending
	stale, moved := 0, map[string]string{} // moved: "file:line" now -> its source
	if incoming {
		p = e.pendingFor(ctx, e.changedFiles(ctx), seeds[0])
		if stale, err = movedSites(ctx, e.graphReads(), p, bySeed, moved); err != nil {
			return nil, err
		}
	}
	// An interface seed lists its implementers; a call through it is certain.
	var specSites []graph.Site
	if len(seeds) == 1 {
		el, ok, err := elementByQN(ctx, e.st, seeds[0])
		if err != nil {
			return nil, err
		}
		if ok && graph.IsInterfaceSpec(el) {
			specSites = bySeed[seeds[0]]
		}
		if ok && incoming {
			impls, err := e.implementers(ctx, el)
			if err != nil {
				return nil, err
			}
			if len(impls.list) > 0 {
				names := make([]string, len(impls.list))
				for i, m := range impls.list {
					names[i] = m.QualifiedName
				}
				resp["implementers"] = names
			}
			if len(impls.unsure) > 0 {
				resp["implementers_uncertain"] = slices.Sorted(maps.Keys(impls.unsure))
			}
			if impls.note != "" {
				resp["implementers_note"] = impls.note
			}
		}
	}
	all := graph.UnionSites(walk, bySeed)
	bySeed = keepSiteFiles(bySeed, keep)
	sites := graph.UnionSites(walk, bySeed)
	callers, cut := cappedNames(graph.SiteEnds(sites))
	if cut {
		resp[key+"_truncated"] = true
	}
	counts := seedCounts(walk, bySeed)
	// A site without a use line is still a caller (callers above), but it has
	// no line to list, so the site list and its total count only lined sites.
	lined := graph.LinedSites(sites)
	limit := graphSiteLimit
	if req.Limit > 0 {
		limit = req.Limit
	}
	targets := walk
	var further []string // the symbols of the callers past the first level
	if depth > 1 {
		reads, level1 := e.graphReads(), []Relation{}
		for _, qn := range graph.SiteEnds(sites) {
			level1 = append(level1, Relation{Symbol: qn})
		}
		more, expanded, cut, err := e.furtherCallers(ctx, reads, walk, level1, depth, keep)
		if err != nil {
			return nil, err
		}
		lines, err := transitiveLines(ctx, reads, e.unheldLines(ctx), more)
		for _, r := range more {
			further = append(further, r.Symbol)
		}
		if err != nil {
			return nil, err
		}
		if len(expanded) > 0 {
			deeper, _, _, err := e.walkSites(ctx, expanded, true, a.RelType)
			if err != nil {
				return nil, err
			}
			targets = append(slices.Clone(walk), deeper...)
		}
		via, err := e.calledBelow(ctx, graph.SiteEnds(sites), more, depth)
		if err != nil {
			return nil, err
		}
		if len(via) > 0 {
			resp["transitive_via"] = via
		}
		resp["depth"], resp["transitive_total"] = depth, len(lines)
		resp["transitive_callers"] = lines[:min(len(lines), limit)]
		if cut {
			resp["truncated"] = true
		}
	}
	var missed unresolvedSites
	switch {
	case incoming:
		missed, err = e.possibleCallers(ctx, &sought{targets: targets, deep: depth > 1}, keep)
	case len(seeds) == 1:
		missed, err = e.possibleCallees(ctx, seeds[0])
	}
	if err != nil {
		return nil, err
	}
	shown := productionFirst(lined)
	if len(shown) > limit {
		shown = shown[:limit]
	}
	if incoming {
		var lost notRead
		own, err := e.selfCallSites(ctx, e.graphReads(), seeds, &lost)
		if err != nil {
			return nil, err
		}
		if own != nil {
			resp["self_calls"] = own
		}
		lost.into(resp)
		p.lost().into(resp)
	}
	resp["seeds"] = walk
	resp["resolved"] = true
	resp["seed_counts"] = counts
	resp["scope"] = scope
	resp["scope_applied"] = true
	resp["filtered_out"] = len(all) - len(sites)
	resp[key] = callers
	if incoming {
		outer, err := e.enclosingNames(ctx, append(slices.Clone(callers), further...))
		if err != nil {
			return nil, err
		}
		if len(outer) > 0 {
			resp["enclosing"] = outer
		}
	}
	rendered, reads := siteLines(shown, siteSeeds(walk, bySeed), len(walk) > 1), e.graphReads()
	unheld := e.unheldLines(ctx)
	for i, s := range shown {
		src, ok := moved[s.File+":"+strconv.Itoa(s.Line)]
		if !ok {
			src, err = reads.lineAt(ctx, s.File, s.Line)
			if err == nil && src == "" && incoming && s.QN == s.File+moduleText {
				src, err = unheld(s.File, s.Line)
			}
			if err != nil {
				return nil, err
			}
		}
		if src != "" {
			rendered[i] += " | " + src
		}
	}
	resp["sites"] = rendered
	resp["total_sites"] = len(lined)
	inTests := 0
	for _, s := range lined {
		if isTestPath(s.File) {
			inTests++
		}
	}
	if inTests > 0 {
		resp["test_sites"] = inTests
	}
	resp["site_limit"] = limit
	resp["rel_types"] = graph.SiteRelTypes(sites)
	if uncertain := uncertainSites(lined, incoming, specSites); uncertain > 0 {
		resp["uncertain_sites"] = uncertain
	}
	if len(shown) < len(lined) {
		resp["truncated"] = true
	}
	if len(sites) == 0 {
		resp["guidance"] = graphEmptyGuidance(key, strings.Join(seeds, ", "))
	} else if g := graphSitesGuidance(seeds, counts, len(shown), len(lined), inTests); g != "" {
		resp["guidance"] = g
	}
	if expandTruncated {
		g, _ := resp["guidance"].(string)
		resp["guidance"] = strings.TrimSpace("Some implementers of this interface spec were not expanded (seeds_truncated is true), so the answer covers the expanded seeds only. " + g)
	}
	if incoming && len(seeds) == 1 {
		var byFramework bool
		if missed.Note, byFramework, err = e.seedNote(ctx, e.graphReads(), seeds[0]); err != nil {
			return nil, err
		}
		if byFramework && len(sites) == 0 {
			resp["guidance"] = missed.Note
		}
	}
	if incoming {
		have := map[string]bool{}
		for _, s := range lined {
			have[s.File+":"+strconv.Itoa(s.Line)] = true
		}
		for _, site := range missed.Sites {
			have[site] = true
		}
		uncommittedAnswer(resp, p, have, keep, stale)
	}
	e.addPossible(resp, "possible_"+key, missed, limit, len(lined))
	return graphDone(resp, req)
}

// transitiveLines renders the callers past the first level, production first,
// as "<file>:<line> <qn> d<level> | <source>".
func transitiveLines(ctx context.Context, reads qnReads, unheld func(string, int) (string, error), rows []Relation) ([]string, error) {
	slices.SortStableFunc(rows, func(a, b Relation) int {
		return cmp.Or(boolCompare(isTestPath(a.File), isTestPath(b.File)), cmp.Compare(a.Depth, b.Depth), cmp.Compare(a.Symbol, b.Symbol))
	})
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		if len(r.Lines) == 0 {
			continue
		}
		line := fmt.Sprintf("%s:%d %s d%d", r.File, r.Lines[0], r.Symbol, r.Depth)
		src, err := reads.lineAt(ctx, r.File, r.Lines[0])
		if err == nil && src == "" {
			src, err = unheld(r.File, r.Lines[0])
		}
		if err != nil {
			return nil, err
		}
		if src != "" {
			line += " | " + src
		}
		out = append(out, line)
	}
	return out, nil
}

// walkSites reads the call sites of seeds, per seed. A caller walk of an
// interface spec also walks the implementers and the sharing specs it
// dispatches through (graph.ExpandSpecSeeds); truncated reports that the
// expansion was capped.
func (e *Engine) walkSites(ctx context.Context, seeds []string, incoming bool, relType string) (walk []string, bySeed map[string][]graph.Site, truncated bool, err error) {
	walk, reads := seeds, e.graphReads()
	if incoming {
		walk, truncated, err = graph.ExpandSpecSeeds(ctx, reads, seeds)
		if err != nil {
			return nil, nil, false, err
		}
	}
	bySeed, err = graph.SitesBySeed(ctx, reads, walk, incoming, relType)
	return walk, bySeed, truncated, err
}

// graphUnknownSeed answers a seed that names no indexed element and no edge.
// It says so, offers up to didYouMeanLimit qualified names found by its last
// segment, and keeps every list key empty so the answer has the usual shape.
func (e *Engine) graphUnknownSeed(ctx context.Context, req QueryRequest, seeds []string, key string, resp map[string]any) (map[string]any, error) {
	candidates, err := e.didYouMean(ctx, seeds[0])
	if err != nil {
		return nil, err
	}
	resp["seeds"] = seeds
	resp["resolved"] = false
	resp["hits"] = []any{}
	resp["reachable"] = false
	resp[key] = []string{}
	resp["sites"] = []string{}
	resp["total_sites"] = 0
	resp["rel_types"] = []string{}
	resp["did_you_mean"] = candidates
	guidance := fmt.Sprintf("The seed %q did not resolve to an indexed element; %s returned no answer for it.", seeds[0], key)
	if len(candidates) > 0 {
		guidance += fmt.Sprintf(" Did you mean %s? Retry %s with one of those qualified names.", strings.Join(candidates, ", "), req.Action)
	} else {
		guidance += fmt.Sprintf(" Resolve it with query (action empty) to a qualified_name, then retry %s with that exact QN.", req.Action)
	}
	truth, err := e.whatExists(ctx, seeds[0])
	if err != nil {
		return nil, err
	}
	if truth != "" {
		guidance = truth + "."
	}
	resp["guidance"] = guidance
	return graphDone(resp, req)
}

// seedsResolved reports whether every seed is known to the graph (graph.Known).
func (e *Engine) seedsResolved(ctx context.Context, seeds []string) (bool, error) {
	for _, seed := range seeds {
		ok, err := graph.Known(ctx, e.st, seed)
		if err != nil || !ok {
			return false, err
		}
	}
	return true, nil
}

// productionFirst orders sites with production callers before test callers,
// each group keeping its order, so a cut keeps production sites.
func productionFirst(sites []graph.Site) []graph.Site {
	out := make([]graph.Site, 0, len(sites))
	for _, s := range sites {
		if !isTestPath(s.File) {
			out = append(out, s)
		}
	}
	for _, s := range sites {
		if isTestPath(s.File) {
			out = append(out, s)
		}
	}
	return out
}

// seedCounts is the distinct-caller count of each seed.
func seedCounts(seeds []string, bySeed map[string][]graph.Site) map[string]int {
	counts := make(map[string]int, len(seeds))
	for _, seed := range seeds {
		distinct := map[string]bool{}
		for _, s := range bySeed[seed] {
			distinct[s.QN] = true
		}
		counts[seed] = len(distinct)
	}
	return counts
}

// graphSitesGuidance names what a site answer left out. A bare name that
// resolved to more than graphSeedLead seeds gets the top seeds by caller count
// as the qualified names to retry with. A cut answer says how many sites it
// shows of how many it found.
func graphSitesGuidance(seeds []string, counts map[string]int, shown, total, inTests int) string {
	var parts []string
	if len(seeds) > graphSeedLead {
		ranked := slices.Clone(seeds)
		sort.SliceStable(ranked, func(i, j int) bool { return counts[ranked[i]] > counts[ranked[j]] })
		var top []string
		for _, seed := range ranked {
			if len(top) == graphSeedLead || counts[seed] == 0 {
				break
			}
			top = append(top, fmt.Sprintf("%s (%d)", seed, counts[seed]))
		}
		if len(top) > 0 {
			parts = append(parts, fmt.Sprintf("The name resolves to %d seeds; retry with a qualified name, the top %d by caller count: %s.", len(seeds), len(top), strings.Join(top, ", ")))
		}
	}
	if shown < total {
		parts = append(parts, fmt.Sprintf("Showing %d of %d sites%s (production callers first); raise limit or pass a qualified name to narrow.", shown, total, InTests(inTests)))
	}
	return strings.Join(parts, " ")
}

// siteLines renders each call site as "<file>:<line> <qn> <confidence>"; the
// caller appends " | <source line>". A site
// also names the seed it reached and the relationship it was read through
// (" seed=<qn> via=<rel_type>") when the answer spans several seeds or the
// relationship is not calls (a value use), so a single-seed call answer stays
// short.
func siteLines(sites []graph.Site, seedOf map[graph.Site]string, multiSeed bool) []string {
	out := make([]string, 0, len(sites))
	for _, s := range sites {
		line := fmt.Sprintf("%s:%d %s %s", s.File, s.Line, s.QN, strconv.FormatFloat(s.Confidence, 'f', -1, 64))
		if multiSeed || s.RelType != "calls" {
			line += fmt.Sprintf(" seed=%s via=%s", seedOf[s], s.RelType)
		}
		out = append(out, line)
	}
	return out
}

// siteSeeds maps each site to the first seed (in walk order) whose sites hold it.
func siteSeeds(walk []string, bySeed map[string][]graph.Site) map[graph.Site]string {
	out := map[graph.Site]string{}
	for _, seed := range walk {
		for _, s := range bySeed[seed] {
			if _, ok := out[s]; !ok {
				out[s] = seed
			}
		}
	}
	return out
}

func (e *Engine) graphContext(ctx context.Context, req QueryRequest, _ graphArgs, seed string, resp map[string]any) (map[string]any, error) {
	out, err := graph.Context(ctx, e.st, seed, req.Limit)
	if errors.Is(err, graph.ErrUnknownNode) {
		return e.graphUnresolved(ctx, resp, req, "seed", req.Query)
	}
	if err != nil {
		return nil, err
	}
	for k, v := range out {
		resp[k] = v
	}
	return graphDone(resp, req)
}

func (e *Engine) graphExplain(ctx context.Context, req QueryRequest, _ graphArgs, seed string, resp map[string]any) (map[string]any, error) {
	out, err := graph.Explain(ctx, e.st, seed)
	if errors.Is(err, graph.ErrUnknownNode) {
		return e.graphUnresolved(ctx, resp, req, "seed", req.Query)
	}
	if err != nil {
		return nil, err
	}
	for k, v := range out {
		resp[k] = v
	}
	return graphDone(resp, req)
}

// queryMemoryArgs are the args of query{action:"memory"}: the sub-command key
// and the reads that take a path, a cwd, a bank or a type list (the envelope
// carries scope).
type queryMemoryArgs struct {
	memoryBaseArgs
	Types []string `json:"types"`
}

// memoryBaseArgs are the args every query{action:"memory"} sub-command takes.
// args.types is not among them: only agent_recall decodes it.
type memoryBaseArgs struct {
	envelopeArgs
	Command string `json:"command"`
	Path    string `json:"path"`
	Query   string `json:"query"`
	Cwd     string `json:"cwd"`
	Bank    string `json:"bank"`
}

// queryMemoryAction decodes query{action:"memory"} args. Only agent_recall takes
// args.types; for every other sub-command the args decode against memoryBaseArgs,
// so types is an unknown key and is refused with the same error any unknown key gets.
func queryMemoryAction(e *Engine, ctx context.Context, req QueryRequest) (map[string]any, error) {
	switch cmd, _ := req.Args["command"].(string); cmd {
	case ccmemory.RecallCommand:
		return queryAction((*Engine).queryMemory)(e, ctx, req)
	case harnessdocs.SearchCommand:
		// The handler decodes its own args (kinds, harness).
		cwd, _ := req.Args["cwd"].(string)
		return e.queryMemory(ctx, req, queryMemoryArgs{memoryBaseArgs: memoryBaseArgs{Command: cmd, Cwd: cwd}})
	}
	base, err := decodeArgs[memoryBaseArgs](req.Args)
	if err != nil {
		return nil, err
	}
	return e.queryMemory(ctx, req, queryMemoryArgs{memoryBaseArgs: base})
}

func (e *Engine) queryMemory(ctx context.Context, req QueryRequest, a queryMemoryArgs) (map[string]any, error) {
	h, ok := queryMemoryCommands[a.Command]
	if !ok {
		return nil, badValue(fmt.Sprintf("unknown memory read command %q (valid: session_recall, memories, view, snapshot, search, agent_recall, harness_search)", a.Command), "send one of them as args.command")
	}
	out, err := h(e, ctx, req, a)
	if err != nil {
		return nil, err
	}
	cmd := a.Command
	if cmd == "" {
		cmd = "search"
	}
	return e.stampProvenance(ctx, out, "memory", "agent memory "+cmd)
}

func (e *Engine) querySessionMemory(ctx context.Context, req QueryRequest, a queryMemoryArgs) (map[string]any, error) {
	return e.SessionMemoryRead(ctx, a.Command, req.Query, req.Limit, a.Scope, a.Cwd, a.Bank)
}

// memoryOff is a memory request to a server started without the memory layer.
func memoryOff() error {
	return badValue("memory not initialized", "start the server with `leankg serve --memory`")
}

// noProjectDir is a session request to a server that has no project directory.
func noProjectDir(what string) error {
	return badValue(what+" requires a project directory", "start the server with --project <dir>")
}

// parseScope is memory.ParseScope as a caller's mistake.
func parseScope(name string) (memory.Scope, error) {
	scope, err := memory.ParseScope(name)
	if err != nil {
		return scope, badValue(err.Error(), "send args.scope as per-project, global or per-project-tagged, or drop it")
	}
	return scope, nil
}

// checkMemoryBank refuses a reserved (isolated) bank named in args.bank. The
// bank-taking verbs (session_recall, memories, session_retain, delete_document)
// call it before any memory root is opened, so a raw name cannot reach isolated
// storage. The error names neither the bank nor its contents.
func checkMemoryBank(bank string) error {
	if memory.ReservedBank(bank) {
		return errs.NewError(errs.InvalidParam,
			"bank is reserved for isolated storage and cannot be addressed by name",
			"omit args.bank to use the default bank for this scope")
	}
	return nil
}

// queryAgentRecall serves args.command=agent_recall (plan 6.5): ranked recall
// over the central memory for the caller's repository. The caller is args.cwd,
// else the engine's project directory, and it names an identity only; the
// router, not this handler, decides which engine answers (KD-8).
func (e *Engine) queryAgentRecall(ctx context.Context, req QueryRequest, a queryMemoryArgs) (map[string]any, error) {
	if auth.ProjectLimited(ctx) {
		return nil, auth.SpanningDenied()
	}
	if err := CheckAgentIdentity("cwd", a.Cwd); err != nil {
		return nil, err
	}
	if e.agentMem == nil {
		return nil, badValue("agent_recall: central memory is not configured on this server",
			"ask the operator to run `leankg serve` without --hosted, on a loopback address or with an auth token")
	}
	mem, err := e.agentMem.Get(ctx)
	if err != nil {
		return nil, err
	}
	e.wireVectors(mem)
	dir := a.Cwd
	if dir == "" {
		dir = e.projectDir
	}
	caller := ""
	if dir != "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, fmt.Errorf("agent_recall: resolve home: %w", err)
		}
		caller = ccmemory.ProjectKey(claudecode.ProjectsRoot(home), dir)
	}
	res, err := ccmemory.Recall(ctx, mem, ccmemory.RecallRequest{
		Query: req.Query, Limit: req.Limit, Scope: a.Scope, Types: a.Types, Caller: caller,
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"command":  res.Command,
		"scope":    res.Scope,
		"project":  res.Project,
		"banks":    res.Banks,
		"count":    res.Count,
		"memories": res.Memories,
	}, nil
}

// CheckAgentIdentity refuses a relative repository identity for agent_recall:
// field is the argument name ("cwd" or "project"). A relative path names no
// repository. ProjectKey would take it as a slug that matches no bank, and the
// caller would silently get the global rows only. An empty value is no identity
// and passes. The MCP layer and the engine share this rule.
func CheckAgentIdentity(field, value string) error {
	if value == "" || filepath.IsAbs(value) {
		return nil
	}
	return errs.NewError(errs.InvalidParam,
		field+" must be an absolute directory path for agent_recall, harness_search and memory writes",
		"pass the repository's absolute path, or omit it to use this server's project")
}

// queryMemoryView reads one memory file by path (RS-21: was ConnectRPC-only).
// The path rides args.path; the top-level query is the fallback.
func (e *Engine) queryMemoryView(ctx context.Context, req QueryRequest, a queryMemoryArgs) (map[string]any, error) {
	path := a.Path
	if path == "" {
		path = req.Query
	}
	return e.MemoryRead(ctx, "view", path, "", 0)
}

func (e *Engine) queryMemorySnapshot(ctx context.Context, _ QueryRequest, _ queryMemoryArgs) (map[string]any, error) {
	return e.MemoryRead(ctx, "snapshot", "", "", 0)
}

// queryMemorySearch serves the search command and the bare memory read. The
// search term rides the top-level `query`, not args.query: the tool's own
// schema advertises `query` as the search text, and session_recall takes it
// from the same place.
func (e *Engine) queryMemorySearch(ctx context.Context, req QueryRequest, a queryMemoryArgs) (map[string]any, error) {
	term := req.Query
	if term == "" {
		term = a.Query
	}
	return e.MemoryRead(ctx, "search", "", term, req.Limit)
}

// ontologyArgs are the args of query{action:"ontology"}. command is the
// sub-command key; cmd is its deprecated alias (CX-44).
type ontologyArgs struct {
	envelopeArgs
	Command string `json:"command"`
	Cmd     string `json:"cmd"`
}

// subCommandKey resolves a sub-command key. command is canonical; alias is the
// deprecated `cmd` spelling, read in this one place. It reports whether the
// alias supplied the key, so the caller can say so in the answer.
func subCommandKey(command, alias string) (string, bool) {
	if command != "" {
		return command, false
	}
	return alias, alias != ""
}

// ontologyCommands is the query{action:"ontology"} sub-command registry.
var ontologyCommands = map[string]func(e *Engine, ctx context.Context, req QueryRequest) (map[string]any, error){
	"": func(e *Engine, ctx context.Context, _ QueryRequest) (map[string]any, error) {
		return e.OntologyMatches(ctx)
	},
	"matches": func(e *Engine, ctx context.Context, _ QueryRequest) (map[string]any, error) {
		return e.OntologyMatches(ctx)
	},
	"trace": func(e *Engine, ctx context.Context, req QueryRequest) (map[string]any, error) {
		return ontology.TraceQuery(ctx, e.st, req.Query)
	},
	"status": func(e *Engine, ctx context.Context, _ QueryRequest) (map[string]any, error) {
		st, err := ontology.OntologyStatus(ctx, e.st)
		if err != nil {
			return nil, err
		}
		return map[string]any{"status": st}, nil
	},
	"concept_search": func(e *Engine, ctx context.Context, req QueryRequest) (map[string]any, error) {
		res, err := ontology.ConceptSearch(ctx, e.st, req.Query, req.Limit)
		if err != nil {
			return nil, err
		}
		return map[string]any{"result": res}, nil
	},
	"feature_flow": func(e *Engine, ctx context.Context, req QueryRequest) (map[string]any, error) {
		return ontology.FeatureFlow(ctx, e.st, req.Query)
	},
	"traceability": func(e *Engine, ctx context.Context, _ QueryRequest) (map[string]any, error) {
		m, err := ontology.TraceabilityMatrix(ctx, e.st)
		if err != nil {
			return nil, err
		}
		return map[string]any{"matrix": m}, nil
	},
}

func (e *Engine) queryOntology(ctx context.Context, req QueryRequest, a ontologyArgs) (map[string]any, error) {
	cmd, alias := subCommandKey(a.Command, a.Cmd)
	// FR-HEA-03: the four full-table cmds (trace/status/feature_flow/
	// traceability) reach Elements() wholesale; on a mega-graph they are
	// refused with the paginated escape hatch named, exactly as Rust's
	// handler returned Ok(refusal). concept_search/matches stay unguarded
	// (KV read / the paginated path itself).
	if ontology.IsFullScanOntologyCmd(cmd) {
		if refusal, err := ontology.RefuseFullScanIfMega(ctx, e.st, "ontology/"+cmd); err != nil {
			return nil, err
		} else if refusal != nil {
			return refusal, nil
		}
	}
	h, ok := ontologyCommands[cmd]
	if !ok {
		return nil, badValue("unknown ontology cmd (valid: matches, trace, status, concept_search, feature_flow, traceability)", "send one of them as args.command")
	}
	out, err := h(e, ctx, req)
	if err == nil && alias && out != nil {
		out["deprecated"] = deprecatedSubCommandNote
	}
	return out, err
}

func (e *Engine) queryCompress(ctx context.Context, req QueryRequest, a compressArgs) (map[string]any, error) {
	return e.compressRun(req, a)
}

func (e *Engine) queryLanguages(_ context.Context, _ QueryRequest) (map[string]any, error) {
	return e.LanguagesStatus(), nil
}

// lspArgs are the args of query{action:"lsp"}.
type lspArgs struct {
	envelopeArgs
	Lang    string `json:"lang"`
	Command string `json:"command"`
	Path    string `json:"path"`
	Limit   int    `json:"limit"`
}

func (e *Engine) queryLSP(ctx context.Context, req QueryRequest, a lspArgs) (map[string]any, error) {
	out, err := e.lspQuery(ctx, withArgLimit(req, a.Limit), a, map[string]any{"query": req.Query})
	if err != nil {
		return nil, err
	}
	return e.stampProvenance(ctx, out, "lsp", "language server symbols ("+a.Lang+")")
}

// patternArgs are the args of query{action:"pattern"}.
type patternArgs struct {
	envelopeArgs
	Pattern string `json:"pattern"`
	Lang    string `json:"lang"`
	Limit   int    `json:"limit"`
}

func (e *Engine) queryPattern(ctx context.Context, req QueryRequest, a patternArgs) (map[string]any, error) {
	out, err := e.patternQuery(ctx, withArgLimit(req, a.Limit), a, map[string]any{"query": req.Query})
	if err != nil {
		return nil, err
	}
	// patternQuery sets its own rung (ast-grep, or the L2 degrade); the
	// fallback here is only for an answer that set none.
	return e.stampProvenance(ctx, out, "ast-grep", "structural pattern match")
}

// withArgLimit applies args.limit to a full-scan action (pattern, lsp). The
// top-level limit wins when both are sent, as the tool schema documents.
func withArgLimit(req QueryRequest, argLimit int) QueryRequest {
	if req.Limit == 0 {
		req.Limit = argLimit
	}
	return req
}

// sessionReadArgs are the args of query{action:"session"}.
type sessionReadArgs struct {
	envelopeArgs
	Command string `json:"command"`
	NodeID  string `json:"node_id"`
}

func (e *Engine) querySession(_ context.Context, req QueryRequest, a sessionReadArgs) (map[string]any, error) {
	return e.SessionRead(a.Command, req.Query, a.NodeID)
}

func (e *Engine) queryPRD(ctx context.Context, req QueryRequest) (map[string]any, error) {
	rows, err := prdindex.Trace(ctx, e.st, req.Query)
	if err != nil {
		return nil, err
	}
	return map[string]any{"requirements": rows, "count": len(rows)}, nil
}

// incidentArgs are the args of query{action:"incidents"}.
type incidentArgs struct {
	envelopeArgs
	Service string `json:"service"`
	Pattern string `json:"pattern"`
	Env     string `json:"env"`
}

func (e *Engine) queryIncidents(ctx context.Context, req QueryRequest, a incidentArgs) (map[string]any, error) {
	k := orgknowledge.New(e.st)
	incidents, err := k.QueryIncidents(ctx, a.Service, a.Pattern, a.Env, req.Limit)
	if err != nil {
		return nil, err
	}
	if incidents == nil {
		incidents = []store.Incident{}
	}
	return map[string]any{"incidents": incidents, "query": map[string]any{
		"service": a.Service, "pattern": a.Pattern,
		"env": a.Env, "limit": req.Limit,
	}}, nil
}

// serviceArgs are the args of the environment and service reads.
type serviceArgs struct {
	envelopeArgs
	Service string `json:"service"`
}

func (e *Engine) queryEnvConflicts(ctx context.Context, _ QueryRequest, a serviceArgs) (map[string]any, error) {
	conflicts, err := orgknowledge.New(e.st).FindEnvConflicts(ctx, a.Service)
	if err != nil {
		return nil, err
	}
	return map[string]any{"conflicts": conflicts, "service": a.Service}, nil
}

// serviceContextArgs are the args of query{action:"service_context"}.
type serviceContextArgs struct {
	envelopeArgs
	Service string `json:"service"`
	Env     string `json:"env"`
}

func (e *Engine) queryServiceContext(ctx context.Context, _ QueryRequest, a serviceContextArgs) (map[string]any, error) {
	return orgknowledge.New(e.st).ServiceContextJSON(ctx, a.Service, a.Env)
}

func (e *Engine) importDocs(ctx context.Context, req ImportRequest) (map[string]any, error) {
	if req.Path == "" {
		return nil, missing("import docs requires path", "send path: the docs directory inside the project")
	}
	dir, _, err := e.projectPath(req.Path)
	if err != nil {
		return nil, err
	}
	res, err := docindex.IndexDocsUnder(ctx, e.st, e.projectRoot(), dir)
	if err != nil {
		return nil, fmt.Errorf("docindex %s: %w", req.Path, err)
	}
	if _, err := e.refreshInventory(ctx); err != nil {
		return nil, err
	}
	return map[string]any{
		"indexed": map[string]any{"files": res.Files, "elements": res.Elements, "skipped": res.Skipped},
	}, nil
}

// prdArgs are the args of import{action:"prd"}.
type prdArgs struct {
	Environment string `json:"environment"`
}

func (e *Engine) importPRD(ctx context.Context, req ImportRequest, a prdArgs) (map[string]any, error) {
	if req.Path == "" {
		return nil, missing("import prd requires path", "send path: a PRD markdown document inside the project")
	}
	env := a.Environment
	if env == "" {
		env = "local"
	}
	_, relDoc, err := e.projectPath(req.Path)
	if err != nil {
		return nil, err
	}
	res, err := prdindex.IndexDocument(ctx, e.st, e.projectRoot(), relDoc, env)
	if err != nil {
		return nil, err
	}
	if _, err := e.refreshInventory(ctx); err != nil {
		return nil, err
	}
	return map[string]any{"prd": res}, nil
}

// importLockWait bounds how long an import or a received push waits for another
// index run. Tests
// set it to zero.
var importLockWait = index.LockWait

// importIndex serves import{action:"repo"} and import{action:"dir"}.
func (e *Engine) importIndex(ctx context.Context, req ImportRequest) (map[string]any, error) {
	if req.Path == "" {
		return nil, missing(fmt.Sprintf("import %s requires path", req.Action), `send path: "." for the project root`)
	}
	target, terr := e.resolveIndexTarget(req.Path)
	if terr != nil {
		return nil, terr
	}
	// Index through the language registry: activation is per target, so
	// importing another codebase re-detects its languages first.
	if e.langsReg != nil {
		if _, aerr := e.langsReg.Activate(ctx, target); aerr != nil {
			return nil, fmt.Errorf("language detection: %w", aerr)
		}
	}
	res, unlock, err := e.extract(ctx, target, e.langsReg, importLockWait)
	defer unlock()
	if errors.Is(err, flock.ErrHeld) {
		return nil, fmt.Errorf("import %s: another index of this project is still running, retry when it finishes: %w", req.Action, err)
	}
	if err != nil {
		return nil, fmt.Errorf("index %s: %w", target, err)
	}
	if _, err := e.refreshInventory(ctx); err != nil {
		return nil, err
	}
	status, serr := e.Status(ctx)
	indexed := map[string]any{
		"files":         res.Files,
		"elements":      res.Elements,
		"relationships": res.Relationships,
		"skipped":       res.Skipped,
	}
	// Name the reconcile's deletions: on an unchanged tree any nonzero count
	// means the walk root did not cover the store's paths (see DeletedFiles).
	if res.DeletedFiles > 0 {
		indexed["deleted_files"] = res.DeletedFiles
	}
	// Files left out because they could not be read or extracted.
	if res.Failed > 0 {
		indexed["failed"] = res.Failed
	}
	if note := res.NotPresentNote(); note != "" {
		indexed["failed_reason"] = note
	}
	// Go files the parser rejected and the regex tier indexed instead.
	if res.ParseFallbacks > 0 {
		indexed["parse_fallbacks"] = res.ParseFallbacks
	}
	delete(status, "contract") // stated by status itself, not by each answer
	out := map[string]any{"indexed": indexed, "status": status}
	if serr != nil {
		// Named, not dropped: the index is already written, only the status
		// read failed, and the caller must be able to tell that apart.
		out["status_error"] = serr.Error()
	}
	return out, nil
}

func (e *Engine) importOntology(ctx context.Context, req ImportRequest) (map[string]any, error) {
	if req.Path == "" {
		return nil, missing("import ontology requires path", "send path: an ontology directory or a concept catalog JSON file")
	}
	opath, _, err := e.projectPath(req.Path)
	if err != nil {
		return nil, err
	}
	if info, err := os.Stat(opath); err == nil && info.IsDir() {
		stats, err := ontology.LoadWorkflows(ctx, e.st, opath)
		if err != nil {
			return nil, err
		}
		if _, err := e.refreshInventory(ctx); err != nil {
			return nil, err
		}
		return map[string]any{"ontology": "synced", "stats": stats}, nil
	}
	return e.OntologyMatch(ctx, opath)
}

// importMissingAction is the refusal for an import with no action.
func importMissingAction(_ *Engine, _ context.Context, _ ImportRequest) (map[string]any, error) {
	return nil, missing("import requires action", "send action: repo, dir, docs, prd, git, memory, session, ontology or read")
}

// importCompressRead serves import{action:"read"}: the path is required here,
// and the reader's args are the typed compressReadArgs.
func importCompressRead(e *Engine, _ context.Context, req ImportRequest, a compressReadArgs) (map[string]any, error) {
	if req.Path == "" {
		return nil, missing("import read requires path", "send path: the file to read")
	}
	return e.compressRead(req.Path, a)
}

// memoryArgs are the args of import{action:"memory"}. Every memory command reads
// its keys from here. withFlatArgs folds the flat curation fields in first, so
// a schema-shaped call (content at the top level) and an args-shaped call read
// the same keys; the target file rides both `path` and `file` for the same reason.
type memoryArgs struct {
	Path                    string   `json:"path"`
	File                    string   `json:"file"`
	Content                 string   `json:"content"`
	Old                     string   `json:"old"`
	New                     string   `json:"new"`
	Text                    string   `json:"text"`
	Payload                 string   `json:"payload"`
	Summary                 string   `json:"summary"`
	SessionID               string   `json:"session_id"`
	NodeID                  string   `json:"node_id"`
	NewPath                 string   `json:"new_path"`
	InsertLine              int      `json:"insert_line"`
	DocumentID              string   `json:"document_id"`
	Bank                    string   `json:"bank"`
	Scope                   string   `json:"scope"`
	Cwd                     string   `json:"cwd"`
	Tags                    []string `json:"tags"`
	Turns                   []string `json:"turns"`
	RetainedThroughUserTurn int      `json:"retained_through_user_turn"`
	Name                    string   `json:"name"`
	Type                    string   `json:"type"`
	Description             string   `json:"description"`
	ID                      string   `json:"id"`
}

// memoryWrite dispatches import{action:"memory"} on its command.
func (e *Engine) memoryWrite(ctx context.Context, req ImportRequest, a memoryArgs) (map[string]any, error) {
	// The central memory writes do not use the markdown memory layer.
	if e.mem == nil && !ccmemory.IsWriteCommand(req.Command) {
		return nil, memoryOff()
	}
	h, ok := memoryWriteCommands[req.Command]
	if !ok {
		return nil, badValue(fmt.Sprintf("unknown memory command %q", req.Command),
			"send command: create, str_replace, insert, delete, delete_document, rename, add, replace, remove, session_retain, remember, forget or supersede")
	}
	return h(e, ctx, req, a)
}

// memFileEdit serves the memory commands that edit one file and report only ok.
func memFileEdit(op func(e *Engine, ctx context.Context, a memoryArgs) error) memoryWriteHandler {
	return func(e *Engine, ctx context.Context, req ImportRequest, a memoryArgs) (map[string]any, error) {
		if err := CheckMemoryBanks(ctx, e.mem, e.projectDir); err != nil {
			return nil, err
		}
		if err := op(e, ctx, a); err != nil {
			return nil, err
		}
		return map[string]any{"ok": true, "command": req.Command}, nil
	}
}

func (e *Engine) memSessionRetain(ctx context.Context, req ImportRequest, a memoryArgs) (map[string]any, error) {
	if err := checkMemoryBank(a.Bank); err != nil {
		return nil, err
	}
	scope, serr := parseScope(a.Scope)
	if serr != nil {
		return nil, serr
	}
	cwd := a.Cwd
	if cwd == "" {
		cwd = e.projectDir
	}
	// K2: tags are first-class on the retain path, so a tag-scoped recall
	// can match what a conversation wrote. The typed list accepts a
	// comma-separated string too ("a,b"), which is the shape an agent most
	// often sends when the schema names one field.
	if err := CheckMemoryBanks(ctx, e.mem, e.projectDir, e.mem.WriteBank(scope, cwd, a.Bank)); err != nil {
		return nil, err
	}
	res, serr := e.mem.SessionRetain(ctx, scope, cwd, a.Bank, a.SessionID, a.Turns, a.RetainedThroughUserTurn, a.Tags)
	if serr != nil {
		return nil, serr
	}
	out := map[string]any{"ok": true, "command": "session_retain", "bank": res.Bank, "written": res.Written, "skipped": res.Skipped, "retained_through_user_turn": res.RetainedThroughUserTurn}
	if res.Written == 0 && res.Skipped > 0 {
		out["warning"] = fmt.Sprintf("nothing written: retained_through_user_turn is at or below the session's stored cursor (stored cursor %d, supplied %d); to append new turns pass a larger retained_through_user_turn (the cumulative count of user turns covered)", res.RetainedThroughUserTurn, a.RetainedThroughUserTurn)
	}
	return out, nil
}

// memCreate keeps the memory-tool contract (create or overwrite), but an
// overwrite is reported, never silent.
func (e *Engine) memCreate(ctx context.Context, req ImportRequest, a memoryArgs) (map[string]any, error) {
	if err := CheckMemoryBanks(ctx, e.mem, e.projectDir); err != nil {
		return nil, err
	}
	existed := e.mem.Exists(a.Path)
	if err := e.mem.Create(ctx, a.Path, a.Content); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "command": req.Command, "overwrote": existed}, nil
}

// memDeleteDocument is the bank-row delete. The REST mount had it (DELETE
// /v1/default/banks/{bank}/documents/{id}) and the MCP surface did not, so an
// MCP client could never remove a memory row.
func (e *Engine) memDeleteDocument(ctx context.Context, _ ImportRequest, a memoryArgs) (map[string]any, error) {
	if err := checkMemoryBank(a.Bank); err != nil {
		return nil, err
	}
	docID := strings.TrimSpace(a.DocumentID)
	if docID == "" {
		return nil, missing("memory: delete_document requires a document_id", "send args.document_id: the id of the memory row to delete")
	}
	scope, serr := parseScope(a.Scope)
	if serr != nil {
		return nil, serr
	}
	cwd := a.Cwd
	if cwd == "" {
		cwd = e.projectDir
	}
	bankName := e.mem.WriteBank(scope, cwd, a.Bank)
	if err := CheckMemoryBanks(ctx, e.mem, e.projectDir, bankName); err != nil {
		return nil, err
	}
	n, derr := e.mem.DeleteDocument(ctx, bankName, docID)
	if derr != nil {
		return nil, derr
	}
	return map[string]any{
		"ok": true, "command": "delete_document", "bank": bankName,
		"document_id": docID, "memory_units_deleted": n,
	}, nil
}

func (e *Engine) readMemoryView(ctx context.Context, path, _ string, _ int) (map[string]any, error) {
	text, err := e.mem.View(ctx, path, 0)
	if err != nil {
		return nil, err
	}
	return map[string]any{"command": "view", "path": path, "content": text}, nil
}

func (e *Engine) readMemorySnapshot(ctx context.Context, _, _ string, _ int) (map[string]any, error) {
	text, err := e.mem.Snapshot(ctx)
	if err != nil {
		return nil, err
	}
	return map[string]any{"command": "snapshot", "content": text}, nil
}

func (e *Engine) readMemorySearch(ctx context.Context, _, query string, limit int) (map[string]any, error) {
	if limit <= 0 {
		limit = 10
	}
	hits, err := e.mem.Search(ctx, query, limit)
	if err != nil {
		return nil, err
	}
	return map[string]any{"command": "search", "hits": hits}, nil
}

// sessionWriteArgs are the args of import{action:"session"}.
type sessionWriteArgs struct {
	SessionID string `json:"session_id"`
	NodeID    string `json:"node_id"`
	Payload   string `json:"payload"`
	Summary   string `json:"summary"`
	Text      string `json:"text"`
}

// sessionWriteHandler serves one import{action:"session"} command.
type sessionWriteHandler func(e *Engine, ctx context.Context, s *session.Store, a sessionWriteArgs) (map[string]any, error)

// sessionWriteCommands is the import{action:"session"} sub-command registry.
var sessionWriteCommands = map[string]sessionWriteHandler{
	"offload": (*Engine).sessionOffload,
	"lesson":  (*Engine).sessionLesson,
}

// sessionWrite wires internal/session into the 4-tool surface: bulky tool
// payloads are offloaded to .leankg/sessions/<id>/refs/<node>.md and restored
// bit-for-bit by session_recall (Rust session/mod.rs parity).
func (e *Engine) sessionWrite(ctx context.Context, req ImportRequest, a sessionWriteArgs) (map[string]any, error) {
	if e.projectDir == "" {
		return nil, noProjectDir("session")
	}
	h, ok := sessionWriteCommands[req.Command]
	if !ok {
		return nil, badValue(fmt.Sprintf("unknown session command %q", req.Command), "send command: offload or lesson")
	}
	return h(e, ctx, session.New(e.projectDir), a)
}

func (e *Engine) sessionOffload(_ context.Context, s *session.Store, a sessionWriteArgs) (map[string]any, error) {
	ref, err := s.Offload(a.SessionID, a.NodeID, []byte(a.Payload), a.Summary)
	if err != nil {
		return nil, err
	}
	return map[string]any{"offloaded": e.relRef(ref)}, nil
}

// sessionLesson stores one lesson. The import schema advertises `summary` for
// this arm and `text` for the lesson itself; text wins, and an empty lesson is
// refused rather than stored (see the measured incident in the CX-44 evidence
// and the earlier fix this keeps).
func (e *Engine) sessionLesson(ctx context.Context, s *session.Store, a sessionWriteArgs) (map[string]any, error) {
	text := a.Text
	if strings.TrimSpace(text) == "" {
		text = a.Summary
	}
	if strings.TrimSpace(text) == "" {
		return nil, missing("session lesson requires text: an empty lesson is unrecallable", "send args.text (or args.summary): the lesson")
	}
	deduped, err := s.AddLessonCtx(ctx, a.SessionID, text)
	if err != nil {
		return nil, err
	}
	return map[string]any{"deduped": deduped}, nil
}
