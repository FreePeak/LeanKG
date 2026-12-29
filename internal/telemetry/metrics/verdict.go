package metrics

// The one place that decides what a look-up asked, what it returned, what the
// agent did next and the verdict. Every usage route reads these.

import (
	"encoding/json"
	"fmt"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/FreePeak/LeanKG/internal/core"
	"github.com/FreePeak/LeanKG/internal/sessionlink"
	"github.com/FreePeak/LeanKG/internal/telemetry"
	"github.com/FreePeak/LeanKG/internal/telemetry/report"
)

// repeatGap is how soon the same question asked again counts as searching
// again when no transcript shows what happened.
const repeatGap = 2 * time.Minute

// IsLookup reports whether a captured call is a question asked of LeanKG.
func IsLookup(c telemetry.CallEvent) bool { return c.Tool == "query" && !c.IsHandshake() }

// CallArgs is the action and query of a call; empty below capture level bodies.
func CallArgs(c telemetry.CallEvent) (action, query string) {
	var a struct {
		Action string `json:"action"`
		Query  string `json:"query"`
	}
	_ = json.Unmarshal([]byte(c.ArgsRedacted), &a)
	if a.Action == "" {
		a.Action = c.Action
	}
	return a.Action, a.Query
}

// Question words a look-up in plain language.
func Question(action, query string) string {
	if query == "" {
		if action == "" {
			action = "search"
		}
		return "A " + action + " look-up (the question was not recorded)"
	}
	switch action {
	case "callers":
		return "Who calls " + query + "?"
	case "callees":
		return "What does " + query + " call?"
	case "impact":
		return "What breaks if " + query + " changes?"
	case "read", "context":
		return "Show " + query
	}
	return "Find " + query
}

// answer is what the recorded response body says about itself.
type answer struct {
	known      bool // a body was recorded and readable
	unresolved bool // the symbol is unknown
	incomplete bool // truncated or has unresolved call sites
	open       bool // lists possible call sites nobody resolved
	ambiguous  bool // lists the symbols a name could be, not an answer
	stale      bool // the index was behind the code
	relation   bool // lists what calls, is called or is impacted
	count      int
	unit       string
	files      []string // files the answer named
	sites      []Place  // call sites the answer listed
}

func readAnswer(c telemetry.CallEvent) answer {
	a := answer{count: c.Hits, unit: "results", files: splitFiles(c.HitFiles)}
	var m map[string]any
	if json.Unmarshal([]byte(c.BodyRedacted), &m) != nil {
		return readCompact(a, c.Action, c.BodyRedacted)
	}
	if r, ok := m["result"].(map[string]any); ok {
		m = r
	}
	// REST, RPC and the web API wrap the compact form.
	if text, ok := m["text"].(string); ok {
		return readCompact(a, c.Action, text)
	}
	a.known = true
	if v, ok := m["resolved"].(bool); ok && !v {
		a.unresolved = true
	}
	a.stale = m["head_sync"] == "stale" || m["freshness"] == "possibly_stale"
	a.relation = m["sites"] != nil || m["impact"] != nil
	// Files that hold the name and were not searched may hold more.
	a.open = m["not_searched"] != nil && m["not_searched"] != ""
	for k, v := range m {
		switch {
		case strings.HasPrefix(k, "possible"):
			switch x := v.(type) {
			case float64:
				a.open = a.open || x > 0
			case []any:
				a.open = a.open || len(x) > 0
			}
		case k == "truncated" || strings.HasSuffix(k, "_truncated"):
			if b, ok := v.(bool); ok && b {
				a.incomplete = true
			}
		case strings.HasPrefix(k, "unresolved"):
			switch x := v.(type) {
			case float64:
				a.incomplete = a.incomplete || x > 0
			case []any:
				a.incomplete = a.incomplete || len(x) > 0
			}
		}
	}
	found := false
	for _, k := range []string{"callers", "callees", "hits", "results", "nodes"} {
		list, ok := m[k].([]any)
		if !ok {
			continue
		}
		a.count, found = len(list), true
		if k != "hits" && k != "nodes" {
			a.unit = k
		}
		break
	}
	if n, ok := m["total_sites"].(float64); ok {
		a.count, a.unit, found = int(n), "call sites", true
	}
	if !found {
		// A body without a list says nothing about emptiness.
		a.count = max(c.Hits, -1)
		a.known = a.unresolved || a.incomplete || a.open
	}
	// A call site reads "<file>:<line> <name> <confidence>".
	if sites, ok := m["sites"].([]any); ok {
		for _, s := range sites {
			line, _ := s.(string)
			loc, _, _ := strings.Cut(line, " ")
			if f, n, ok := strings.Cut(loc, ":"); ok {
				a.files = append(a.files, f)
				if at, err := strconv.Atoi(n); err == nil {
					a.sites = append(a.sites, Place{Path: f, Line: at})
				}
			}
		}
	}
	// Impact and hit lists name elements; the file is the name's first part.
	for _, k := range []string{"impact", "hits"} {
		list, _ := m[k].([]any)
		for _, it := range list {
			e, _ := it.(map[string]any)
			if f, _ := e["file_path"].(string); f != "" {
				a.files = append(a.files, f)
			} else if qn, _ := e["qn"].(string); qn != "" {
				f, _, _ := strings.Cut(qn, "::")
				a.files = append(a.files, f)
			}
		}
	}
	slices.Sort(a.files)
	a.files = slices.Compact(a.files)
	return a
}

// Place is one line an answer named.
type Place struct {
	Path string
	Line int
}

// Named is what a recorded answer named: the call sites and the files. ok is
// false when the body says nothing readable; incomplete when it was cut.
func Named(c telemetry.CallEvent) (sites []Place, files []string, incomplete, ok bool) {
	a := readAnswer(c)
	return a.sites, a.files, a.incomplete, a.known
}

func (a answer) empty() bool { return a.unresolved || (a.known && a.count == 0) }

// seenCall is c with every file its answer named, so that a used call site
// counts like a used hit.
func seenCall(c telemetry.CallEvent, a answer) telemetry.CallEvent {
	c.HitFiles = strings.Join(a.files, "\n")
	return c
}

// nextStep reads what the agent did after c, from its transcript window (nil
// when the client has no grant or the call is not linked) and, failing that,
// from the next look-up of the same session.
func nextStep(c telemetry.CallEvent, a answer, w *sessionlink.Window, later []telemetry.CallEvent) report.NextStep {
	_, query := CallArgs(c)
	if w != nil && w.Matched != nil {
		asked := termSet(query)
		for i, tc := range w.FollowUps {
			if i >= fallbackK {
				break
			}
			if len(asked) == 0 || (!tc.IsLeanKG && tc.Norm != "grep" && tc.Norm != "glob") {
				continue
			}
			if overlap(termSet(tc.Args), asked) == len(asked) {
				return report.NextStep{Kind: report.NextSearchedAgain, Detail: tc.Norm + " " + query}
			}
		}
		sig := SignalsFor(seenCall(c, a), *w)
		switch {
		case sig.Requery:
			return report.NextStep{Kind: report.NextSearchedAgain, Detail: "asked LeanKG again"}
		case sig.HitsUsed > 0:
			return report.NextStep{Kind: report.NextUsedResult, Detail: fmt.Sprintf("used %d of %d returned files", sig.HitsUsed, sig.HitsReturned)}
		case sig.Fallback:
			return report.NextStep{Kind: report.NextSearchedElsewhere, Detail: strings.Join(sig.FallbackTools, ", ")}
		}
		return report.NextStep{Kind: report.NextMovedOn}
	}
	if query != "" {
		for _, n := range later {
			if n.TS.Sub(c.TS) > repeatGap {
				break
			}
			if _, q := CallArgs(n); strings.EqualFold(q, query) {
				return report.NextStep{Kind: report.NextSearchedAgain, Detail: "asked LeanKG the same thing again"}
			}
		}
	}
	return report.NextStep{Kind: report.NextUnknown}
}

// cause names why a look-up returned nothing, or "" when it returned something.
func cause(c telemetry.CallEvent, a answer) string {
	switch {
	case c.Outcome == telemetry.OutcomeRefused:
		return "refused"
	case c.Outcome == telemetry.OutcomeTimeout:
		return "timeout"
	case isError(c.Outcome):
		return "error"
	case c.Outcome == telemetry.OutcomeCold:
		return "not_indexed"
	// A compact list of candidates is classified as holding no hit.
	// A complete answer that lists nothing says there is nothing: that is found.
	case c.Outcome == telemetry.OutcomeZeroHit && !a.ambiguous || a.unresolved ||
		a.empty() && c.AnswerMark != telemetry.MarkComplete:
		return "not_found"
	}
	return ""
}

// complete reports that the answer itself records it left nothing out: it
// lists a relation, in Go files, which are the ones the server checks for
// unresolved call sites, and nothing marks it cut or open. A text search makes
// no such claim.
func (a answer) complete(action string) bool {
	switch action {
	case "callers", "callees", "impact":
	default:
		return false
	}
	return a.relation && len(a.files) > 0 && !slices.ContainsFunc(a.files, func(f string) bool { return path.Ext(f) != ".go" })
}

// count adds one look-up to j and reports whether it is judged. Without the mark or a body no row can be full,
// so none of its outcomes counts among the judged.
func count(j *report.Judgement, l judged) bool {
	c, v := l.call, l.lookup.Verdict
	unmarked := c.AnswerMark == telemetry.MarkUnrecorded
	switch {
	case !core.ClaimsCompleteness(l.lookup.Action):
		j.CannotJudge.NoClaim++
		return false
	case unmarked && (c.BodyRedacted == "" || v == report.VerdictUnknown):
		j.CannotJudge.BeforeMark++
		return false
	case v == report.VerdictFull:
		j.Full++
	case v == report.VerdictPartial:
		j.Partial++
	case v == report.VerdictNone:
		j.Failed++
	default:
		j.CannotJudge.NoClaim++
		return false
	}
	j.Judged++
	return true
}

// verdict rests on what the look-up recorded when it ran and on a repeated
// search after it, on nothing else.
func verdict(c telemetry.CallEvent, a answer, next report.NextStep) (string, string) {
	switch {
	case cause(c, a) != "":
		return report.VerdictNone, report.BasisAnswer
	case a.incomplete || a.open || a.stale || c.BudgetTrimmedTokens > 0 ||
		c.AnswerMark == telemetry.MarkPartial || c.AnswerMark == telemetry.MarkNotVerified ||
		c.Outcome == telemetry.OutcomeDegraded || c.Outcome == telemetry.OutcomeStale:
		return report.VerdictPartial, report.BasisAnswer
	case next.Kind == report.NextSearchedAgain:
		return report.VerdictPartial, report.BasisNextStep
	// The engine's own mark counts for every language; a row without one is
	// judged by its body.
	case c.Outcome == telemetry.OutcomeOK && (c.AnswerMark == telemetry.MarkComplete ||
		(c.AnswerMark == "" || c.AnswerMark == telemetry.MarkUnrecorded) && a.complete(c.Action)):
		return report.VerdictFull, report.BasisAnswer
	}
	return report.VerdictUnknown, report.BasisNone
}
