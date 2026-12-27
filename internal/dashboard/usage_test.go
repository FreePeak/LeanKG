package dashboard

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/FreePeak/LeanKG/internal/sessionlink"
	"github.com/FreePeak/LeanKG/internal/telemetry"
)

// seedUsage writes one session of four synthetic look-ups: answered and asked
// again, unknown symbol, error, and a repeat that nothing can judge.
func seedUsage(t *testing.T, granted bool) *Server {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("LEANKG_HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv("LEANKG_TELEMETRY", "")
	st, err := telemetry.OpenStore(context.Background(), home, false)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	call := func(i int, q, outcome, body string) telemetry.CallEvent {
		c := telemetry.CallEvent{ID: fmt.Sprintf("call-%d", i), TS: now.Add(time.Duration(i-10) * time.Minute), Method: telemetry.MethodToolsCall,
			Tool: "query", Action: "callers", Transport: "stdio", Project: "/synthetic/demo", SessionID: "claude-code:s1", LatencyMS: int64(10 * i),
			ArgsRedacted: `{"action":"callers","query":"` + q + `"}`, Outcome: outcome, BodyRedacted: body, OutTokensPost: 100}
		c.ClientName = "claude-code"
		return c
	}
	calls := []telemetry.CallEvent{
		call(1, "Parse", "ok", `{"resolved":true,"callers":["a"]}`),
		call(2, "Parse", "ok", `{"resolved":true,"callers":["a","b"]}`),
		call(3, "Nope", "ok", `{"resolved":false,"callers":[]}`),
		call(4, "Boom", "error:LEANKG_ERROR_INDEX_UNAVAILABLE", ""),
		call(5, "Cut", "ok", `{"resolved":true,"callers":["a"],"truncated":true}`),
	}
	if err := st.InsertCalls(context.Background(), calls); err != nil {
		t.Fatal(err)
	}
	if granted {
		cfg := telemetry.Config{Capture: telemetry.Bodies, Sessions: telemetry.SessionsConfig{Enabled: true, Clients: []string{"claude-code"}},
			Consent: telemetry.Consent{GrantedAt: now, GrantedBy: "cli", Version: telemetry.ConsentVersion}}
		if err := telemetry.SaveConfig(home, cfg); err != nil {
			t.Fatal(err)
		}
		win, err := json.Marshal(sessionlink.Window{Prompt: "Who calls Parse?", Matched: &sessionlink.ToolCall{ID: "t1", IsLeanKG: true, TS: calls[0].TS},
			FollowUps: []sessionlink.ToolCall{{ID: "t2", Norm: "grep", Args: `{"pattern":"Parse"}`, Result: "12345678"}}})
		if err != nil {
			t.Fatal(err)
		}
		if err := st.UpsertLinks(context.Background(), []telemetry.SessionLink{{CallID: "call-1", SessionID: "claude-code:s1", Window: string(win), LinkedAt: now}}); err != nil {
			t.Fatal(err)
		}
	}
	_ = st.Close()
	srv, err := New(Options{Home: home, Adapters: nil, UserHome: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.led.close)
	return srv
}

func getJSON(t *testing.T, srv *Server, path string) any {
	t.Helper()
	rec := do(t, srv.Handler(), http.MethodGet, path, nil, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("%s: %d %s", path, rec.Code, rec.Body.String())
	}
	var v any
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

// dynamicKeys are objects whose keys are data.
var dynamicKeys = map[string]bool{"by_client": true, "transcripts": true, "state": true, "text_values": true}

// sameShape fails when got has not the keys and types of want; null matches
// anything and lists are compared by their first element.
func sameShape(t *testing.T, at string, want, got any) {
	t.Helper()
	if want == nil || got == nil {
		return
	}
	if reflect.TypeOf(want) != reflect.TypeOf(got) {
		t.Errorf("%s: got %T, contract %T", at, got, want)
		return
	}
	switch w := want.(type) {
	case map[string]any:
		g := got.(map[string]any)
		for k, v := range w {
			if _, ok := g[k]; !ok && k != "local_root" { // sent to this machine only
				t.Errorf("%s.%s: missing", at, k)
				continue
			}
			if !dynamicKeys[k] && g[k] != nil {
				sameShape(t, at+"."+k, v, g[k])
			}
		}
		for k := range g {
			if _, ok := w[k]; !ok {
				t.Errorf("%s.%s: not in the contract", at, k)
			}
		}
	case []any:
		if g := got.([]any); len(w) > 0 && len(g) > 0 {
			sameShape(t, at+"[0]", w[0], g[0])
		}
	}
}

func contract(t *testing.T, name string) any {
	t.Helper()
	b, err := os.ReadFile("testdata/contract/" + name + ".json")
	if err != nil {
		t.Fatal(err)
	}
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func num(v any, keys ...string) int {
	for _, k := range keys {
		v = v.(map[string]any)[k]
	}
	return int(v.(float64))
}

func TestCountsAgreeAcrossRoutes(t *testing.T) {
	srv := seedUsage(t, false)
	const api, win = "/api/dashboard/v1/", "?days=7"
	over := getJSON(t, srv, api+"overview"+win).(map[string]any)
	fail := getJSON(t, srv, api+"failures"+win)
	list := getJSON(t, srv, api+"sessions"+win).([]any)
	page := getJSON(t, srv, api+"sessions/claude-code:s1"+win)

	sameShape(t, "failures", contract(t, "failures"), fail)
	sameShape(t, "sessions", contract(t, "sessions"), list)
	sameShape(t, "session", contract(t, "session"), page)
	sameShape(t, "capabilities", contract(t, "capabilities"), getJSON(t, srv, api+"capabilities"))

	verdicts := map[string]int{}
	for _, v := range list[0].(map[string]any)["lookups"].([]any) {
		verdicts[v.(string)]++
	}
	want := map[string]int{"partial": 2, "none": 2, "unknown": 1}
	if !reflect.DeepEqual(verdicts, want) {
		t.Errorf("verdicts = %v, want %v", verdicts, want)
	}
	if n := num(over, "totals", "lookups"); n != 5 {
		t.Errorf("lookups = %d, want 5", n)
	}
	if f := num(over, "totals", "failed"); f != num(fail, "total") || f != verdicts["none"] {
		t.Errorf("failed: overview %d, failures %d, sessions %d", f, num(fail, "total"), verdicts["none"])
	}
	causes := 0
	for _, c := range over["causes"].([]any) {
		causes += num(c, "count")
	}
	if causes != num(fail, "total") {
		t.Errorf("causes sum %d, total %d", causes, num(fail, "total"))
	}
	if num(over, "totals", "first_time") != verdicts["full"] || num(over, "totals", "unknown") != verdicts["unknown"] || num(over, "totals", "second_search") != verdicts["partial"] {
		t.Errorf("groups %v disagree with verdicts %v", over["totals"], verdicts)
	}
	if d := over["daily"].([]any); len(d) != 7 {
		t.Errorf("days = %d, want every day of the window", len(d))
	}
	for _, bad := range []string{"overview?days=8", "overview?project=nope"} {
		if rec := do(t, srv.Handler(), http.MethodGet, api+bad, nil, ""); rec.Code < 400 {
			t.Errorf("%s: %d, want an error", bad, rec.Code)
		}
	}
}

func TestSessionInsight(t *testing.T) {
	for _, granted := range []bool{true, false} {
		page := getJSON(t, seedUsage(t, granted), "/api/dashboard/v1/sessions/claude-code:s1").(map[string]any)
		sameShape(t, "session", contract(t, "session"), page)
		byKey := map[string]map[string]any{}
		keys := []string{}
		for _, v := range page["insight"].([]any) {
			m := v.(map[string]any)
			keys = append(keys, m["key"].(string))
			byKey[m["key"].(string)] = m
		}
		want, source := []string{"result", "cost"}, "none"
		if granted {
			want, source = []string{"result", "effect", "cost", "action"}, "prompt"
		}
		if !reflect.DeepEqual(keys, want) {
			t.Fatalf("granted=%v: insight %v, want %v", granted, keys, want)
		}
		if got := page["session"].(map[string]any)["title_source"]; got != source {
			t.Errorf("granted=%v: title_source %v", granted, got)
		}
		ids := func(k string) int { return len(byKey[k]["lookup_ids"].([]any)) }
		sum := func(k string, fields ...string) (n int) {
			for _, f := range fields {
				n += num(byKey[k], "text_values", f)
			}
			return n
		}
		if sum("result", "full", "partial", "none", "unknown") != ids("result") {
			t.Errorf("result counts disagree: %v", byKey["result"])
		}
		_, plain := byKey["cost"]["text_values"].(map[string]any)["plain_tokens"]
		if plain != granted {
			t.Errorf("granted=%v: plain_tokens present %v", granted, plain)
		}
		if granted && (sum("effect", "used", "searched_again", "searched_elsewhere") != ids("effect") || sum("action", "count") != ids("action")) {
			t.Errorf("counts disagree: %v %v", byKey["effect"], byKey["action"])
		}
	}
}

func metricsByKey(v any) map[string]map[string]any {
	out := map[string]map[string]any{}
	for _, m := range v.(map[string]any)["metrics"].([]any) {
		e := m.(map[string]any)
		out[e["key"].(string)] = e
	}
	return out
}

func TestOverviewMetrics(t *testing.T) {
	const api, win = "/api/dashboard/v1/", "?days=7"
	srv := seedUsage(t, true)
	over := getJSON(t, srv, api+"overview"+win)
	sameShape(t, "overview", contract(t, "overview"), over)
	got := metricsByKey(over)
	for k := range metricsByKey(contract(t, "overview")) {
		if got[k] == nil {
			t.Errorf("metric %s is missing", k)
		}
	}
	verdicts, again := map[string]int{}, 0
	cards := getJSON(t, srv, api+"sessions"+win).([]any)
	for _, c := range cards {
		again += num(c, "searched_again")
		for _, v := range c.(map[string]any)["lookups"].([]any) {
			verdicts[v.(string)]++
		}
	}
	for k, want := range map[string]int{
		"lookups": 5, "sessions": len(cards), "full": verdicts["full"], "partial": verdicts["partial"], "none": verdicts["none"],
		"unknown": verdicts["unknown"], "searched_again": again,
		"recalls": 0, "dropped_events": num(getJSON(t, srv, api+"consent"), "dropped_events"),
	} {
		if v := got[k]["value"]; v == nil || int(v.(float64)) != want {
			t.Errorf("%s = %v, want %d", k, v, want)
		}
	}
	if got["none"]["value"].(float64) != float64(num(getJSON(t, srv, api+"failures"+win), "total")) {
		t.Error("none disagrees with failures")
	}
	if got["recall_hit_rate"]["value"] != nil || got["lookups"]["previous"] != nil || got["baseline_tokens"]["value"] != nil {
		t.Errorf("unmeasured values must be null: %v %v %v", got["recall_hit_rate"], got["lookups"], got["baseline_tokens"])
	}

	st, err := telemetry.OpenStore(context.Background(), srv.opts.Home, false)
	if err != nil {
		t.Fatal(err)
	}
	old := telemetry.CallEvent{ID: "old", TS: time.Now().AddDate(0, 0, -20), Tool: "query", Method: telemetry.MethodToolsCall, SessionID: "x:old", Outcome: "ok"}
	if err := st.InsertCalls(context.Background(), []telemetry.CallEvent{old}); err != nil {
		t.Fatal(err)
	}
	_ = st.Close()
	if p := metricsByKey(getJSON(t, srv, api+"overview"+win))["lookups"]["previous"]; p == nil || p.(float64) != 0 {
		t.Errorf("a fully recorded empty window is 0, got %v", p)
	}

	t.Setenv("HOME", t.TempDir())
	empty, err := New(Options{Home: t.TempDir(), UserHome: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	none := metricsByKey(getJSON(t, empty, api+"overview"))
	for _, k := range []string{"lookups", "p95_ms", "out_tokens", "recalls"} {
		if none[k]["value"] != nil {
			t.Errorf("%s = %v with recording off, want null", k, none[k]["value"])
		}
	}
}

// Another process may purge the ledger: what this server reads next is the
// ledger that is there now, not the deleted one.
func TestLedgerReadsFollowAPurgeElsewhere(t *testing.T) {
	home := t.TempDir()
	seed := func(id string) {
		st, err := telemetry.OpenStore(t.Context(), home, false)
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()
		if err := st.InsertCalls(t.Context(), []telemetry.CallEvent{{ID: id, TS: time.Now(), Method: telemetry.MethodToolsCall, Tool: "query", Action: "search"}}); err != nil {
			t.Fatal(err)
		}
	}
	srv := testServer(t, home, func(o *Options) { o.Now = time.Now })
	t.Cleanup(srv.led.close)
	ids := func() (out []string) {
		st, err := srv.led.store(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		calls, err := st.Calls(t.Context(), telemetry.CallFilter{})
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range calls {
			out = append(out, c.ID)
		}
		return out
	}
	purge := func() {
		for _, suffix := range []string{"", "-wal", "-shm"} {
			_ = os.Remove(telemetry.DBPath(home) + suffix)
		}
	}
	seed("old")
	if got := ids(); !slices.Equal(got, []string{"old"}) {
		t.Fatalf("before the purge: %v", got)
	}
	purge()
	if got := ids(); len(got) != 0 {
		t.Errorf("after the purge: %v, want nothing", got)
	}
	seed("new")
	if got := ids(); !slices.Equal(got, []string{"new"}) {
		t.Errorf("after new recording: %v", got)
	}
}
