package metrics

import (
	"testing"

	"github.com/FreePeak/LeanKG/internal/telemetry"
	"github.com/FreePeak/LeanKG/internal/telemetry/report"
)

// At level metadata no body is recorded: the mark alone says whether an answer
// was whole.
func TestMarkIsJudgedWithoutABody(t *testing.T) {
	for mark, want := range map[string]string{
		telemetry.MarkComplete:    report.VerdictFull,
		telemetry.MarkPartial:     report.VerdictPartial,
		telemetry.MarkNotVerified: report.VerdictPartial,
		telemetry.MarkUnrecorded:  report.VerdictUnknown,
		"":                        report.VerdictUnknown,
	} {
		c := telemetry.CallEvent{Tool: "query", Action: "impact", Outcome: telemetry.OutcomeOK, Hits: 4, HitFiles: "a/a.py", AnswerMark: mark}
		if got, _ := verdict(c, readAnswer(c), report.NextStep{}); got != want {
			t.Errorf("mark %q: %s, want %s", mark, got, want)
		}
	}
}

// An empty mark says that the answer cannot be judged: its body does not make
// it whole. Only a row from before the mark is read that way.
func TestAnEmptyMarkIsNotReadAsWholeFromTheBody(t *testing.T) {
	body := `{"callers":["a.go::F"],"sites":["a.go:3 F calls"],"resolved":true,"freshness":"fresh"}`
	for mark, want := range map[string]string{"": report.VerdictUnknown, telemetry.MarkUnrecorded: report.VerdictFull} {
		c := telemetry.CallEvent{Tool: "query", Action: "callers", Outcome: telemetry.OutcomeOK, Hits: 1, BodyRedacted: body, AnswerMark: mark}
		if got, _ := verdict(c, readAnswer(c), report.NextStep{}); got != want {
			t.Errorf("mark %q: %s, want %s", mark, got, want)
		}
	}
}
