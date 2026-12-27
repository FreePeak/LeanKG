package dashboard

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/FreePeak/LeanKG/internal/telemetry"
	"github.com/FreePeak/LeanKG/internal/telemetry/metrics"
)

// realShape seeds what real data looked like: agents next to scripts, a
// project recorded as an agent's folder name, error texts with braces and one
// benchmark run per question and arm.
func realShape(t *testing.T) (*Server, string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("LEANKG_HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv("LEANKG_TELEMETRY", "")
	ctx := context.Background()
	real := filepath.Join(t.TempDir(), "work", "my-repo")
	if err := os.MkdirAll(real, 0o755); err != nil {
		t.Fatal(err)
	}
	encoded := "/synthetic/agent/projects/" + strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			return r
		}
		return '-'
	}, real)
	st, err := telemetry.OpenStore(ctx, home, false)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	call := func(client, project, outcome, reason, code, body string) telemetry.CallEvent {
		n++
		c := telemetry.CallEvent{ID: fmt.Sprintf("c%02d", n), TS: time.Now().Add(time.Duration(n-60) * time.Minute), Method: telemetry.MethodToolsCall,
			Tool: "query", Action: "callers", Project: project, SessionID: client + ":s", Outcome: outcome, OutcomeReason: reason, ErrorCode: code,
			ArgsRedacted: `{"action":"callers","query":"Parse"}`, BodyRedacted: body}
		c.ClientName = client
		return c
	}
	full := `{"resolved":true,"callers":["a"]}`
	calls := []telemetry.CallEvent{
		call("claude-code", encoded, "ok", "", "", full),
		call("claude-code", encoded, "ok", "", "", ""),
		call("curl", "/synthetic/demo", "ok", "", "", ""),
		call("python-urllib", "/synthetic/demo", "error:E_BAD_ARGS", `E_BAD_ARGS: {"field":"query","got":null}`, "E_BAD_ARGS", ""),
		call("undici", "/synthetic/demo", "error:E_BAD_ARGS", `E_BAD_ARGS: {"field":"limit","got":-1}`, "E_BAD_ARGS", ""),
		call("codex", "/synthetic/demo", "error:unclassified", `decode request: invalid {payload}`, "", ""),
	}
	hello := call("curl", "/synthetic/never-asked", "ok", "", "", "")
	hello.Method, hello.Tool = "initialize", ""
	if err := st.InsertCalls(ctx, append(calls, hello)); err != nil {
		t.Fatal(err)
	}
	runs := t.TempDir()
	var lines []string
	for _, task := range []string{"relations", "lookups"} {
		for _, arm := range []string{"with", "without"} {
			lines = append(lines, fmt.Sprintf(`{"repo":%q,"arm":%q,"run_idx":1,"repo_sha":"abc","prompt_sha256":"def","valid":true,"input_tokens":1000,"output_tokens":10,"num_turns":3,"duration_s":25.175,"total_cost_usd":0.152,"tool_calls":4,"file_reads":2}`, task, arm))
		}
	}
	lines = append(lines, `{"group":"relations","token_change_pct":-4.5,"target_pct":-20,"score":0.9,"score_target":0.9,"met":false}`)
	if err := os.WriteFile(filepath.Join(runs, "runs.jsonl"), []byte(strings.Join(lines, "\n")), 0o600); err != nil {
		t.Fatal(err)
	}
	imp, err := metrics.ParseABDir(runs, time.Now())
	if err != nil || len(imp.Warnings) > 0 {
		t.Fatal(err, imp.Warnings)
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
	return srv, encoded
}

func TestRealShapedData(t *testing.T) {
	srv, encoded := realShape(t)
	const api = "/api/dashboard/v1/"
	o := getJSON(t, srv, api+"overview").(map[string]any)

	// One definition: a look-up is in exactly one of the four counts.
	total := num(o, "totals", "first_time") + num(o, "totals", "second_search") + num(o, "totals", "failed") + num(o, "totals", "unknown")
	if total != num(o, "totals", "lookups") || num(o, "totals", "first_time") != num(metricsByKey(o)["full"], "value") {
		t.Errorf("totals %v", o["totals"])
	}
	days := 0
	for _, d := range o["daily"].([]any) {
		days += num(d, "first_time") + num(d, "second_search") + num(d, "failed") + num(d, "unknown")
	}
	if days != num(o, "totals", "lookups") {
		t.Errorf("days sum to %v of %v", days, o["totals"])
	}

	clients := fmt.Sprint(o["clients"])
	if strings.Contains(clients, "curl") || !strings.Contains(clients, "scripts") || !strings.Contains(clients, "codex") {
		t.Errorf("clients %s", clients)
	}
	scripts := getJSON(t, srv, api+"overview?client=scripts").(map[string]any)
	if num(scripts, "totals", "lookups") != 3 {
		t.Errorf("scripts totals %v", scripts["totals"])
	}

	breakdowns := o["breakdowns"].(map[string]any)
	projects := fmt.Sprint(breakdowns["by_project"])
	if !strings.Contains(projects, "label:my-repo") {
		t.Errorf("by project %s", projects)
	}
	reasons := breakdowns["outcome_reason"].([]any)
	first := reasons[0].(map[string]any)
	if len(reasons) != 2 || first["key"] != "E_BAD_ARGS" || first["label"] != "Bad args" || num(first, "count") != 2 ||
		!strings.Contains(first["detail"].(string), "{") || strings.Contains(fmt.Sprint(first["label"], reasons[1].(map[string]any)["label"]), "{") {
		t.Errorf("reasons %v", reasons)
	}

	caps := getJSON(t, srv, api+"capabilities").(map[string]any)
	names := map[string]int{}
	for _, p := range caps["projects"].([]any) {
		m := p.(map[string]any)
		names[m["name"].(string)] = num(m, "lookups")
		if m["name"] == "my-repo" && !strings.Contains(m["path_label"].(string), filepath.Base(encoded)) {
			t.Errorf("the full value is gone: %v", m)
		}
	}
	if len(names) != 2 || names["my-repo"] != 2 || names["demo"] != 4 {
		t.Errorf("projects %v", names)
	}

	b := o["benchmark"].(map[string]any)
	if b["enough_runs"] != false || num(b, "questions") != 2 || num(b, "runs") != 4 || len(b["metrics"].([]any)) == 0 {
		t.Errorf("benchmark %v", b)
	}
	rules := fmt.Sprint(b["rules"])
	if !strings.Contains(rules, "group:relations") || !strings.Contains(rules, "met:false") {
		t.Errorf("rules %s", rules)
	}
	if rec := do(t, srv.Handler(), http.MethodGet, api+"sessions?client=scripts", nil, ""); !strings.Contains(rec.Body.String(), "curl:s") {
		t.Errorf("sessions of scripts: %s", rec.Body.String())
	}
}
