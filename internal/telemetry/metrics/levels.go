package metrics

import (
	"github.com/FreePeak/LeanKG/internal/telemetry"
	"github.com/FreePeak/LeanKG/internal/telemetry/report"
)

// directionOnlyBelow is the number of questions a level needs before its
// figures say more than a direction.
const directionOnlyBelow = 6

// benchLevels is the benchmark by difficulty: per level one row for each of its
// pass rule results, or one row computed from its runs when none was imported.
func benchLevels(runs []telemetry.ABRun, rules []telemetry.ABRule) []report.BenchLevel {
	var out []report.BenchLevel
	for _, level := range telemetry.Levels() {
		var ofLevel []telemetry.ABRun
		for _, r := range runs {
			if r.Level == level {
				ofLevel = append(ofLevel, r)
			}
		}
		paired := pairedRuns(ofLevel)
		questions := map[string]bool{}
		for _, r := range paired {
			questions[r.Task] = true
		}
		row := report.BenchLevel{Level: level, Questions: len(questions), DirectionOnly: len(questions) < directionOnlyBelow}
		judged := false
		for _, r := range rules {
			if r.Level != level {
				continue
			}
			judged = true
			rr := row
			rr.Group, rr.TokenChangePct, rr.Score, rr.ScoreTarget = r.Group, &r.TokenChangePct, r.Score, r.ScoreTarget
			rr.Met = &r.Met
			out = append(out, rr)
		}
		if judged || len(paired) == 0 {
			continue
		}
		for _, m := range controlledPanel(paired) {
			switch {
			case m.Metric == "tokens" && m.With.N > 0 && m.Without.Mean > 0:
				row.TokenChangePct = Value(100 * (m.With.Mean - m.Without.Mean) / m.Without.Mean)
			case m.Metric == "judge_score" && m.With.N > 0:
				row.Score = Value(m.With.Mean)
			}
		}
		out = append(out, row)
	}
	return out
}
