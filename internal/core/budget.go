package core

import (
	"context"
	"encoding/json"
	"github.com/FreePeak/LeanKG/internal/telemetry"
	"maps"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/FreePeak/LeanKG/internal/budget"
)

// Answer is one query answer as every transport sees it. Body is the answer
// after the token budget and is what each transport writes; Raw is the engine
// answer before the budget (capture reads it); Stats is the budget accounting.
type Answer struct {
	Body  any
	Text  string // the compact form, set when the request asked for it
	Raw   map[string]any
	Stats budget.Stats
}

// QueryAnswer runs Query and applies the token budget. It is the one place
// every transport gets its budget: REST, ConnectRPC, the web API and MCP all
// call it, so the same request is cut the same way on each.
//
// The cap is args.token_budget when the caller sets one, else the budget
// table's cap for the action (see internal/budget).
func (e *Engine) QueryAnswer(ctx context.Context, req QueryRequest) (Answer, error) {
	req.Action = CanonicalAction(req.Action)
	override, err := tokenBudgetArg(req.Args)
	if err != nil {
		return Answer{}, err
	}
	var mark string
	wanted := telemetry.MarkWanted(ctx) && ClaimsCompleteness(req.Action)
	if wanted {
		req.Style.mark = &mark
		defer func() { telemetry.NoteMark(ctx, mark) }()
	}
	if req.Format == FormatCompact {
		var leftOut int
		req.Style.maxBytes, req.Style.leftOut = compactBudget(req.Action, override), &leftOut
		text, raw, err := e.Compact(ctx, req)
		if err != nil {
			return Answer{Raw: raw}, err
		}
		ans := Answer{Body: map[string]any{"text": text}, Text: text, Raw: raw}
		if leftOut > 0 {
			ans.Stats = budget.Stats{Truncated: true,
				PreTruncationToken: (len(text) + leftOut) / budget.TokenCharsPerToken,
				Actual:             len(text) / budget.TokenCharsPerToken}
		}
		return ans, nil
	}
	added := &addedLines{}
	ctx = context.WithValue(ctx, addedKey{}, added)
	out, err := e.Query(ctx, req)
	if err != nil {
		return Answer{Raw: out}, err
	}
	body, st := EnforceBudget(out, req.Action, override)
	if st.Truncated && added.used {
		// Without the added lines, so that the cap takes no row for them.
		added.bare = true
		if out, err = e.Query(ctx, req); err != nil {
			return Answer{Raw: out}, err
		}
		body, st = EnforceBudget(out, req.Action, override)
	}
	if st.Truncated {
		body, st = sitesFirst(out, req.Action, override, body, st)
	}
	if wanted {
		// Read from the answer in hand. Its fields cannot show that every use
		// was checked, so a structured answer is never marked complete: it is
		// not verified when a field says so, else it makes no claim.
		mark = ""
		if state := ReadState(out); st.Truncated || state.Stale || state.Open || state.Incomplete {
			mark = telemetry.MarkNotVerified
		}
	}
	return Answer{Body: body, Raw: out, Stats: st}, nil
}

// sitesFirst gives up the source text of site lines, from the last one on,
// before the cap takes a site. body and st are the answer cut as it is.
func sitesFirst(out map[string]any, action string, override int, body any, st budget.Stats) (any, budget.Stats) {
	type at struct {
		key string
		i   int
	}
	var texts []at
	bare, sites := maps.Clone(out), map[string]map[string]bool{} // by key with texts
	for _, key := range slices.Sorted(maps.Keys(out)) {
		lines, _ := out[key].([]string)
		cut := slices.Clone(lines)
		for i, l := range lines {
			if site, _, ok := strings.Cut(l, " | "); ok {
				cut[i], bare[key], texts = site, cut, append(texts, at{key, i})
				sites[key] = map[string]bool{}
			}
		}
		if set := sites[key]; set != nil {
			for _, l := range cut {
				set[l] = true
			}
		}
	}
	if len(texts) == 0 {
		return body, st
	}
	// with is the answer holding the first n texts.
	with := func(n int) (any, budget.Stats) {
		m := maps.Clone(bare)
		for _, t := range texts[:n] {
			lines := slices.Clone(m[t.key].([]string))
			lines[t.i] = out[t.key].([]string)[t.i]
			m[t.key] = lines
		}
		return EnforceBudget(m, action, override)
	}
	// listed ranks an answer by the rows it holds, then by those held whole.
	listed := func(v any) (n int) {
		m, _ := v.(map[string]any)
		for key, set := range sites {
			// An answer that was not cut still holds the engine's own type.
			lines, _ := m[key].([]string)
			if cut, ok := m[key].([]any); ok {
				for _, l := range cut {
					s, _ := l.(string)
					lines = append(lines, s)
				}
			}
			for _, s := range lines {
				n += 1 << 20
				if site, _, _ := strings.Cut(s, " | "); set[site] {
					n++
				}
			}
		}
		return n
	}
	least, _ := with(0)
	if listed(least) <= listed(body) {
		return body, st // it already holds as much, with its texts
	}
	// As many texts as fit without costing one of those rows.
	n := sort.Search(len(texts), func(n int) bool { b, _ := with(n + 1); return listed(b) < listed(least) })
	body, leastSt := with(n)
	st.Actual = leastSt.Actual
	return body, st
}

// EnforceBudget caps an answer at override tokens, or at the table's cap for
// the action when override is 0. An empty action is capped as the ladder
// router, "search", which answers search hits. Typed engine payloads are
// round-tripped through JSON so the budget marker can attach to them.
func EnforceBudget(v any, action string, override int) (any, budget.Stats) {
	key := budgetAction(action)
	if key == "" {
		key = "search"
	}
	maxTokens := override
	if maxTokens == 0 {
		maxTokens = budget.TokenBudget{}.MaxTokensForTool(key)
	}
	if m, ok := v.(map[string]any); ok {
		return budget.TokenBudget{}.ApplyMax(m, key, maxTokens)
	}
	if raw, err := json.Marshal(v); err == nil {
		var round map[string]any
		if json.Unmarshal(raw, &round) == nil {
			return budget.TokenBudget{}.ApplyMax(round, key, maxTokens)
		}
	}
	return budget.TokenBudget{}.ApplyMax(v, key, maxTokens)
}

// budgetAction is the budget row of action: implementers answers with callers
// rows and is cut as callers is.
func budgetAction(action string) string {
	if CanonicalAction(action) == verbImplementers {
		return "callers"
	}
	return action
}

// tokenBudgetArg reads args.token_budget, the caller's own cap in tokens. An
// absent argument is 0 (the table's cap). A JSON number, a Go integer or a
// decimal string (the proto wire carries strings) must be a positive whole
// number.
func tokenBudgetArg(args map[string]any) (int, error) {
	return ParseTokenBudget(args["token_budget"])
}

// ResolveTokenBudget is the token cap one answer of action gets, by the rule
// QueryAnswer applies: the caller's token_budget when set, else the action's
// table cap. A transport with its own request field calls it so its answer is
// cut by the same rule as every other transport.
func ResolveTokenBudget(action string, token any) (int, error) {
	override, err := ParseTokenBudget(token)
	if err != nil {
		return 0, err
	}
	if override > 0 {
		return override, nil
	}
	return budget.TokenBudget{}.MaxTokensForTool(budgetAction(action)), nil
}

// queryGraphAction names the budget row query-graph is cut by (ToolBudgets).
const queryGraphAction = "query_graph"

// The query-graph answer is sized between these bounds after the caller's
// budget is resolved: below the floor it is too thin to read, above the
// ceiling it is too large to return.
const (
	queryGraphMinTokens = 200
	queryGraphMaxTokens = 20_000
)

// ResolveQueryGraphBudget is the token cap a query-graph answer gets: the
// ResolveTokenBudget cap clamped to [200, 20000]. Every transport that answers
// query-graph calls it, so the clamp has one home.
func ResolveQueryGraphBudget(token any) (int, error) {
	n, err := ResolveTokenBudget(queryGraphAction, token)
	if err != nil {
		return 0, err
	}
	return min(max(n, queryGraphMinTokens), queryGraphMaxTokens), nil
}

// ParseTokenBudget reads a token budget from a decoded request value: a JSON
// number, a Go integer or a decimal string. nil is absent (0). Anything else
// must be a positive whole number.
func ParseTokenBudget(v any) (int, error) {
	if v == nil {
		return 0, nil
	}
	var n int64
	switch t := v.(type) {
	case float64:
		if t != math.Trunc(t) || t > math.MaxInt32 || t < 1 {
			return 0, invalidTokenBudget()
		}
		return int(t), nil
	case int:
		n = int64(t)
	case int32:
		n = int64(t)
	case int64:
		n = t
	case string:
		p, err := strconv.ParseInt(t, 10, 64)
		if err != nil {
			return 0, invalidTokenBudget()
		}
		n = p
	default:
		return 0, invalidTokenBudget()
	}
	if n < 1 || n > math.MaxInt32 {
		return 0, invalidTokenBudget()
	}
	return int(n), nil
}

func invalidTokenBudget() error {
	return badValue("token_budget must be a positive whole number", "send args.token_budget as a positive whole number, or drop it")
}
