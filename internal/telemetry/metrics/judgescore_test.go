package metrics

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/FreePeak/LeanKG/internal/telemetry"
)

// A judge score of 0 is a completely wrong answer: it counts in the average,
// through import, store and panel. A run nobody scored does not.
func TestJudgeScoreZeroIsNotUnscored(t *testing.T) {
	dir, ctx := t.TempDir(), context.Background()
	row := func(arm string, idx string) string {
		return `{"repo":"gin","arm":"` + arm + `","run_idx":` + idx + `,"repo_sha":"` + sha40 + `","prompt_sha256":"` + sha64 + `","valid":true,"input_tokens":1}` + "\n"
	}
	trial := func(task, extra string) string {
		return `{"arm":"with","task":"` + task + `","trial":1,"tokens":1` + extra + `,"pins":{"corpus_sha":"` + sha40 + `","tool_shas":{"leankg":"` + sha40 + `"},"prompt_version":"v2","prompt_sha256":"` + sha64 + `"}}` + "\n"
	}
	writeFile(t, filepath.Join(dir, "runs.jsonl"), row("with", "1")+row("without", "1")+row("without", "2"))
	writeFile(t, filepath.Join(dir, "scores.jsonl"),
		`{"repo":"gin","arm":"with","run_idx":1,"judge_model":"m","score":0}`+"\n"+
			`{"repo":"gin","arm":"without","run_idx":1,"judge_model":"m","score":4}`+"\n")
	writeFile(t, filepath.Join(dir, "trials.jsonl"),
		trial("judged-zero", `,"judged":true`)+trial("plain-zero", `,"judge_score":0`)+trial("unscored", ""))
	imp, err := ParseABDir(dir, t0)
	if err != nil {
		t.Fatal(err)
	}
	st, err := telemetry.OpenSQLite(ctx, filepath.Join(t.TempDir(), "t.db"), false)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.InsertABRuns(ctx, imp.Runs); err != nil {
		t.Fatal(err)
	}
	runs, err := st.ABRuns(ctx)
	if err != nil {
		t.Fatal(err)
	}
	scored, unscored := 0, 0
	for _, r := range runs {
		if r.JudgeScore == nil {
			unscored++
		} else {
			scored++
		}
	}
	if scored != 4 || unscored != 2 {
		t.Fatalf("scored=%d unscored=%d, want 4 and 2", scored, unscored)
	}
	for _, m := range controlledPanel(runs) {
		if m.Metric == "judge_score" && (m.With.N != 3 || m.With.Mean != 0 || m.Without.Mean != 4) {
			t.Fatalf("judge_score with=%+v without=%+v", m.With, m.Without)
		}
	}
}
