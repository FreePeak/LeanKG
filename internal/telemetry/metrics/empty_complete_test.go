package metrics

import (
	"testing"

	"github.com/FreePeak/LeanKG/internal/telemetry"
	"github.com/FreePeak/LeanKG/internal/telemetry/report"
)

// "0 callers, complete" is a right and full answer at both capture levels; an
// unknown symbol stays not found.
func TestCompleteZeroIsFull(t *testing.T) {
	const zero = "-- callers of a/a.go::F: 0; complete; index fresh\n"
	const unknown = "-- not found: F\n"
	for name, tc := range map[string]struct {
		body, mark, want string
	}{
		"metadata":        {"", telemetry.MarkComplete, report.VerdictFull},
		"bodies":          {zero, telemetry.MarkComplete, report.VerdictFull},
		"unknown symbol":  {unknown, "", report.VerdictNone},
		"unknown, marked": {unknown, telemetry.MarkComplete, report.VerdictNone},
		"zero, unmarked":  {zero, "", report.VerdictNone},
	} {
		c := telemetry.CallEvent{Tool: "query", Action: "callers", Outcome: telemetry.OutcomeOK, BodyRedacted: tc.body, AnswerMark: tc.mark}
		if got, _ := verdict(c, readAnswer(c), report.NextStep{}); got != tc.want {
			t.Errorf("%s: %s, want %s", name, got, tc.want)
		}
	}
}
