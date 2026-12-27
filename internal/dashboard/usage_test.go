package dashboard

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/FreePeak/LeanKG/internal/telemetry"
)

// seedUsage writes one session of four synthetic look-ups: answered and asked
// again, unknown symbol, error, and a repeat that nothing can judge.
func seedUsage(t *testing.T) *Server {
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
		call(4, "Boom", "error:LEANKG_ERROR_INTERNAL", ""),
		call(5, "Cut", "ok", `{"resolved":true,"callers":["a"],"truncated":true}`),
	}
	if err := st.InsertCalls(context.Background(), calls); err != nil {
		t.Fatal(err)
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
var dynamicKeys = map[string]bool{"by_client": true, "transcripts": true, "state": true}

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
			if _, ok := g[k]; !ok {
				t.Errorf("%s.%s: missing", at, k)
				continue
			}
			if !dynamicKeys[k] {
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
	srv := seedUsage(t)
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
	if num(over, "totals", "first_time") != verdicts["full"]+verdicts["unknown"] || num(over, "totals", "second_search") != verdicts["partial"] {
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
