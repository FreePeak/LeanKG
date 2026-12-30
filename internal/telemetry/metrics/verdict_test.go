package metrics

import (
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/telemetry"
	"github.com/FreePeak/LeanKG/internal/telemetry/report"
)

// A verdict rests only on what the look-up recorded when it ran and on a
// repeated search after it.
func TestVerdictComesFromTheRecord(t *testing.T) {
	const clean = `{"resolved":true,"seeds":["a.go::F"],"callers":["b.go::g"],"sites":["b.go:3 b.go::g 0.9"],"total_sites":1,"freshness":"fresh"}`
	with := func(extra string) string { return strings.TrimSuffix(clean, "}") + "," + extra + "}" }
	call := func(action, body string) telemetry.CallEvent {
		return telemetry.CallEvent{Action: action, Outcome: telemetry.OutcomeOK, BodyRedacted: body, AnswerMark: telemetry.MarkUnrecorded}
	}
	stale := call("callers", clean)
	stale.Outcome, stale.Freshness = telemetry.OutcomeStale, "possibly_stale"
	trimmed := call("callers", clean)
	trimmed.BudgetTrimmedTokens = 40
	asked, used, moved := report.NextStep{Kind: report.NextSearchedAgain}, report.NextStep{Kind: report.NextUsedResult}, report.NextStep{Kind: report.NextUnknown}

	for name, c := range map[string]struct {
		call        telemetry.CallEvent
		next        report.NextStep
		want, basis string
	}{
		"complete relation answer": {call("callers", clean), moved, report.VerdictFull, report.BasisAnswer},
		"open sites":               {call("callers", with(`"possible_callers":["c.go:4 | x.F()"],"possible_total":1`)), moved, report.VerdictPartial, report.BasisAnswer},
		"files not searched":       {call("callers", with(`"not_searched":"big.go holds the name and is not indexed"`)), moved, report.VerdictPartial, report.BasisAnswer},
		"cut":                      {call("callers", with(`"truncated":true`)), moved, report.VerdictPartial, report.BasisAnswer},
		"trimmed to the budget":    {trimmed, moved, report.VerdictPartial, report.BasisAnswer},
		"stale":                    {stale, moved, report.VerdictPartial, report.BasisAnswer},
		"index behind HEAD":        {call("callers", with(`"head_sync":"stale"`)), moved, report.VerdictPartial, report.BasisAnswer},
		"searched again":           {call("callers", clean), asked, report.VerdictPartial, report.BasisNextStep},
		"nothing found":            {call("callers", `{"resolved":false}`), moved, report.VerdictNone, report.BasisAnswer},
		// Nothing below records that the answer was complete.
		"used, answer not recorded": {call("callers", ""), used, report.VerdictUnknown, report.BasisNone},
		"a text search":             {call("search", `{"hits":[{"file_path":"a.go"}]}`), used, report.VerdictUnknown, report.BasisNone},
		"open sites not checkable":  {call("callers", strings.ReplaceAll(clean, ".go", ".py")), moved, report.VerdictUnknown, report.BasisNone},
	} {
		v, basis := verdict(c.call, readAnswer(c.call), c.next)
		if v != c.want || basis != c.basis {
			t.Errorf("%s: %s (%s), want %s (%s)", name, v, basis, c.want, c.basis)
		}
	}
}
