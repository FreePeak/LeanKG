package dashboard

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/FreePeak/LeanKG/internal/telemetry"
	"github.com/FreePeak/LeanKG/internal/telemetry/metrics"
)

// Runs and pass rule records may carry a level. The overview then shows one row
// per level, and marks a level with fewer than 6 questions.
func TestBenchmarkByLevel(t *testing.T) {
	ctx, home, dir := context.Background(), t.TempDir(), t.TempDir()
	sha := strings.Repeat("a", 40)
	lines := []string{
		`{"group":"all","token_change_pct":-4,"target_pct":-20,"met":false}`,
		`{"group":"relations","level":"hard","token_change_pct":-30,"target_pct":-20,"score":0.9,"score_target":0.8,"met":true}`,
		`{"group":"names","level":"hard","token_change_pct":5,"target_pct":-20,"met":false}`,
		`{"group":"bad","level":"extreme","token_change_pct":1,"target_pct":-20,"met":false}`,
	}
	run := func(q int, level, arm string, tokens int) {
		lines = append(lines, fmt.Sprintf(`{"repo":"q%d","arm":%q,"run_idx":1,"level":%q,"repo_sha":%q,"prompt_sha256":%q,"valid":true,"input_tokens":%d}`,
			q, arm, level, sha, sha, tokens))
	}
	for q := range 6 {
		run(q, "easy", "with", 50)
		run(q, "easy", "without", 100)
	}
	run(6, "hard", "with", 90)
	run(6, "hard", "without", 100)
	run(7, "", "with", 1)
	run(7, "", "without", 1)
	if err := os.WriteFile(filepath.Join(dir, "r.jsonl"), []byte(strings.Join(lines, "\n")), 0o600); err != nil {
		t.Fatal(err)
	}
	imp, err := metrics.ParseABDir(dir, time.Now())
	if err != nil || len(imp.Warnings) != 1 || !strings.Contains(imp.Warnings[0], `"extreme"`) {
		t.Fatal(err, imp.Warnings)
	}
	st, err := telemetry.OpenStore(ctx, home, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.InsertABRuns(ctx, imp.Runs); err != nil {
		t.Fatal(err)
	}
	if err := st.InsertABRules(ctx, imp.Rules); err != nil {
		t.Fatal(err)
	}
	_ = st.Close()
	srv, err := New(Options{Home: home, UserHome: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.led.close)
	b := getJSON(t, srv, "/api/dashboard/v1/overview").(map[string]any)["benchmark"].(map[string]any)
	if rules := b["rules"].([]any); len(rules) != 1 {
		t.Errorf("rules without a level: %v", rules)
	}
	var got []string
	for _, l := range b["levels"].([]any) {
		m := l.(map[string]any)
		got = append(got, fmt.Sprint(m["level"], " ", m["group"], " ", m["questions"], " ", m["direction_only"], " ", m["token_change_pct"], " ", m["score"], " ", m["met"]))
	}
	want := []string{
		"easy <nil> 6 false -50 <nil> <nil>",
		"hard names 1 true 5 <nil> false",
		"hard relations 1 true -30 0.9 true",
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("levels\n got %q\nwant %q", got, want)
	}
}
