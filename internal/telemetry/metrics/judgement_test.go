package metrics

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/FreePeak/LeanKG/internal/telemetry"
	"github.com/FreePeak/LeanKG/internal/telemetry/report"
)

// Only rows that could have been answered in full are judged, and the kind of
// client narrows every figure.
func TestJudgementAndClientKind(t *testing.T) {
	ctx := context.Background()
	st, err := telemetry.OpenSQLite(ctx, filepath.Join(t.TempDir(), "t.db"), false)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	now := time.Now()
	row := func(id, client, action, outcome, mark string) telemetry.CallEvent {
		return telemetry.CallEvent{ID: id, TS: now, Method: telemetry.MethodToolsCall, Tool: "query", Action: action,
			Identity: telemetry.Identity{ClientName: client}, Outcome: outcome, AnswerMark: mark}
	}
	ok, miss := telemetry.OutcomeOK, telemetry.OutcomeZeroHit
	if err := st.InsertCalls(ctx, []telemetry.CallEvent{
		row("1", "claude-code", "impact", ok, telemetry.MarkComplete),
		row("2", "claude-code", "callers", ok, telemetry.MarkNotVerified),
		row("3", "claude-code", "callers", miss, ""),
		row("4", "claude-code", "search", miss, ""),
		row("5", "curl", "callers", ok, telemetry.MarkComplete),
		row("6", "claude-code", "callers", miss, telemetry.MarkUnrecorded),
	}); err != nil {
		t.Fatal(err)
	}
	for kind, want := range map[string]report.Judgement{
		"":          {Judged: 4, Full: 2, Partial: 1, Failed: 1, CannotJudge: report.CannotJudge{BeforeMark: 1, NoClaim: 1}},
		KindAgents:  {Judged: 3, Full: 1, Partial: 1, Failed: 1, CannotJudge: report.CannotJudge{BeforeMark: 1, NoClaim: 1}},
		KindScripts: {Judged: 1, Full: 1},
	} {
		v := View{Since: now.Add(-time.Hour), Now: now, Level: telemetry.Metadata, Kind: kind}
		got, err := Totals(ctx, st, v)
		if err != nil {
			t.Fatal(err)
		}
		judged := 0
		for _, d := range got.Daily {
			for _, l := range d.Lookups {
				if l.Judged {
					judged++
				}
			}
		}
		if judged != want.Judged {
			t.Errorf("kind %q: the days hold %d judged look-ups, want %d", kind, judged, want.Judged)
		}
		if got.Judgement != want {
			t.Errorf("kind %q: %+v, want %+v", kind, got.Judgement, want)
		}
		if n := want.Judged + want.CannotJudge.BeforeMark + want.CannotJudge.NoClaim; got.Totals.Lookups != n {
			t.Errorf("kind %q: %d look-ups, want %d", kind, got.Totals.Lookups, n)
		}
	}
}
