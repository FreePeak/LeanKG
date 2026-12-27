package metrics

// The one place that decides what a look-up asked, what it returned, what the
// agent did next and the verdict. Every usage route reads these.

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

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
	count      int
	unit       string
	files      []string // files the answer named
	sites      []Place  // call sites the answer listed
}

func readAnswer(c telemetry.CallEvent) answer {
	a := answer{count: c.Hits, unit: "results", files: splitFiles(c.HitFiles)}
	var m map[string]any
	if json.Unmarshal([]byte(c.BodyRedacted), &m) != nil {
		return a
	}
	if r, ok := m["result"].(map[string]any); ok {
		m = r
	}
	a.known = true
	if v, ok := m["resolved"].(bool); ok && !v {
		a.unresolved = true
	}
	for k, v := range m {
		switch {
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
		a.known = a.unresolved || a.incomplete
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
	case c.Outcome == telemetry.OutcomeZeroHit || a.empty():
		return "not_found"
	}
	return ""
}

// verdict applies the rules in order; compared holds missed-places results of
// comparisons already run, by call id.
func verdict(c telemetry.CallEvent, a answer, next report.NextStep, compared map[string]bool) (string, string) {
	if cause(c, a) != "" {
		return report.VerdictNone, report.BasisAnswer
	}
	missed, ran := compared[c.ID]
	switch {
	case ran && missed:
		return report.VerdictPartial, report.BasisCompared
	case a.incomplete || c.Outcome == telemetry.OutcomeDegraded:
		return report.VerdictPartial, report.BasisAnswer
	case next.Kind == report.NextSearchedAgain:
		return report.VerdictPartial, report.BasisNextStep
	case ran:
		return report.VerdictFull, report.BasisCompared
	case next.Kind == report.NextUsedResult:
		return report.VerdictFull, report.BasisNextStep
	}
	return report.VerdictUnknown, report.BasisNone
}
