package metrics

import (
	"slices"

	"github.com/FreePeak/LeanKG/internal/sessionlink"
	"github.com/FreePeak/LeanKG/internal/telemetry/report"
)

// insight is at most four sentences' numbers, each only when its data exists.
// Without a transcript only the result and the cost are known.
func (js judgedSession) insight() []report.Insight {
	verdicts := map[string]any{report.VerdictFull: 0, report.VerdictPartial: 0, report.VerdictNone: 0, report.VerdictUnknown: 0}
	next := map[string]int{}
	var all, followed []string
	var ms, tokens int64
	causes := []string{}
	for _, l := range js.lookups {
		id := l.lookup.ID
		all = append(all, id)
		verdicts[l.lookup.Verdict] = verdicts[l.lookup.Verdict].(int) + 1
		ms += l.lookup.LatencyMS
		tokens += l.lookup.Tokens
		switch k := l.lookup.NextStep.Kind; k {
		case report.NextUsedResult, report.NextSearchedAgain, report.NextSearchedElsewhere:
			next[k]++
			followed = append(followed, id)
		}
		if l.cause != "" {
			causes = append(causes, l.cause)
		}
	}
	linked := len(js.windows) > 0
	out := []report.Insight{{Key: "result", TextValues: verdicts, LookupIDs: all}}
	if linked && len(followed) > 0 {
		out = append(out, report.Insight{Key: "effect", LookupIDs: followed, TextValues: map[string]any{
			"used": next[report.NextUsedResult], "searched_again": next[report.NextSearchedAgain], "searched_elsewhere": next[report.NextSearchedElsewhere],
		}})
	}
	cost := map[string]any{"time_ms": ms, "tokens": tokens}
	if linked {
		cost["plain_tokens"] = plainTokens(js.windows) // estimate: bytes/4
	}
	out = append(out, report.Insight{Key: "cost", TextValues: cost, LookupIDs: all})
	if linked && len(causes) > 0 {
		top := countBy(causes)[0].Key
		var ids []string
		for _, l := range js.lookups {
			if l.cause == top {
				ids = append(ids, l.lookup.ID)
			}
		}
		t := causeText[top]
		out = append(out, report.Insight{Key: "action", LookupIDs: ids, TextValues: map[string]any{
			"cause": top, "title": t.Title, "count": len(ids), "text": t.Fix.Text, "command": t.Fix.Command,
		}})
	}
	return out
}

// plainTokens estimates what the plain searches that followed returned, each
// search counted once.
func plainTokens(windows []sessionlink.Window) int {
	seen := []string{}
	bytes := 0
	for _, w := range windows {
		for _, tc := range w.FollowUps[:min(len(w.FollowUps), fallbackK)] {
			if !tc.IsLeanKG && sessionlink.IsDiscovery(tc.Norm) && !slices.Contains(seen, tc.ID) {
				seen = append(seen, tc.ID)
				bytes += len(tc.Result)
			}
		}
	}
	return bytes / 4
}
