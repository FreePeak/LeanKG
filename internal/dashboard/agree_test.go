package dashboard

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/FreePeak/LeanKG/internal/index"
)

// overviewAgrees checks that every count of one overview answer says the same.
func overviewAgrees(t *testing.T, name string, v any) {
	t.Helper()
	o := v.(map[string]any)
	list := func(x any) []any { return x.([]any) }
	sum := func(rows []any, key string) (n int) {
		for _, r := range rows {
			if val := r.(map[string]any)[key]; val != nil {
				n += int(val.(float64))
			}
		}
		return n
	}
	eq := func(what string, got, want int) {
		if got != want {
			t.Errorf("%s: %s = %d, want %d", name, what, got, want)
		}
	}
	lookups, daily, metric := num(o, "totals", "lookups"), list(o["daily"]), metricsByKey(o)
	value := func(k string) int {
		if m := metric[k]; m != nil && m["value"] != nil {
			return int(m["value"].(float64))
		}
		return 0
	}
	eq("groups", num(o, "totals", "first_time")+num(o, "totals", "second_search")+num(o, "totals", "failed")+num(o, "totals", "unknown"), lookups)
	for _, k := range []string{"first_time", "second_search", "failed", "unknown"} {
		eq("daily "+k, sum(daily, k), num(o, "totals", k))
	}
	for _, d := range daily {
		day := d.(map[string]any)
		eq("day lookups "+day["date"].(string), len(list(day["lookups"])), num(day, "first_time")+num(day, "second_search")+num(day, "failed")+num(day, "unknown"))
		// The latency chart draws these look-ups, so they are the ones the totals count.
		for _, l := range list(day["lookups"]) {
			q := l.(map[string]any)
			if _, ok := q["latency_ms"].(float64); !ok {
				t.Errorf("%s: look-up %v of %s has no latency_ms", name, q["id"], day["date"])
			}
			if _, ok := q["action"].(string); !ok {
				t.Errorf("%s: look-up %v of %s has no action", name, q["id"], day["date"])
			}
		}
		for client, n := range day["by_client"].(map[string]any) {
			if n.(float64) < 1 {
				t.Errorf("%s: empty client %s", name, client)
			}
		}
	}
	eq("clients", sum(list(o["clients"]), "lookups"), lookups)
	eq("causes", sum(list(o["causes"]), "count"), num(o, "totals", "failed"))
	eq("metric lookups", value("lookups"), lookups)
	eq("metric none", value("none"), num(o, "totals", "failed"))
	eq("metric partial", value("partial"), num(o, "totals", "second_search"))
	eq("metric unknown", value("unknown"), num(o, "totals", "unknown"))
	eq("metric full", value("full"), num(o, "totals", "first_time"))
	for _, k := range []string{"lookups", "full", "partial", "none", "unknown"} {
		eq("actions "+k, sum(list(o["actions"]), k), value(k))
	}
	for _, k := range []string{"out_tokens", "tokens_saved"} {
		eq("actions "+k, sum(list(o["actions"]), k), value(k))
		eq("daily_metrics "+k, sum(list(o["daily_metrics"]), k), value(k))
	}
	b := o["breakdowns"].(map[string]any)
	for _, k := range []string{"by_client", "by_action", "link_status"} {
		eq(k, sum(list(b[k]), "count"), lookups)
	}
	eq("banks and verbs", sum(list(b["by_bank"]), "count"), sum(list(b["memory_verb"]), "count"))
	for _, r := range list(b["memory_verb"]) {
		if r.(map[string]any)["key"] == "recall" {
			eq("recalls", int(r.(map[string]any)["count"].(float64)), value("recalls"))
		}
	}
	if bm, ok := o["benchmark"].(map[string]any); ok {
		eq("benchmark runs", num(bm, "runs"), value("benchmark_runs"))
	}
}

func TestOverviewAgreesWithItself(t *testing.T) {
	overviewAgrees(t, "fixture", contract(t, "overview"))
	overviewAgrees(t, "handler", getJSON(t, seedUsage(t, true), "/api/dashboard/v1/overview?days=7"))
}

// listsAreLists fails wherever the contract holds a list and got holds null.
func listsAreLists(t *testing.T, at string, want, got any) {
	t.Helper()
	switch w := want.(type) {
	case []any:
		g, ok := got.([]any)
		if !ok {
			t.Errorf("%s: %v, want a list", at, got)
			return
		}
		if len(w) > 0 && len(g) > 0 {
			listsAreLists(t, at+"[0]", w[0], g[0])
		}
	case map[string]any:
		g, _ := got.(map[string]any)
		for k, v := range w {
			if g != nil && !dynamicKeys[k] && g[k] != nil || isList(v) && g != nil && !dynamicKeys[k] {
				listsAreLists(t, at+"."+k, v, g[k])
			}
		}
	}
}

func isList(v any) bool { _, ok := v.([]any); return ok }

func TestNoListIsNullOnAnEmptyStore(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("LEANKG_HOME", t.TempDir())
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	srv, err := New(Options{Home: t.TempDir(), UserHome: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	for _, route := range []string{"capabilities", "overview", "sessions", "failures", "memory", "consent"} {
		got := getJSON(t, srv, "/api/dashboard/v1/"+route)
		listsAreLists(t, route, contract(t, route), got)
	}
}

func TestLocalRootOnlyForThisMachine(t *testing.T) {
	srv := seedUsage(t, false)
	dir := index.CanonicalRoot(t.TempDir())
	srv.opts.Dirs = func() []string { return []string{dir} }
	srv.opts.Open = func(context.Context, string) (Code, func(), error) { return stateCode{elements: 1}, func() {}, nil }
	srv.opts.Probe = probeOf(map[string]stateCode{index.CanonicalRoot(dir): {elements: 1}})
	for _, c := range []struct {
		remote, host, forwarded string
		want                    bool
	}{
		{"127.0.0.1:50000", "127.0.0.1:9701", "", true},
		{"192.0.2.1:50000", "127.0.0.1:9701", "", false},
		{"127.0.0.1:50000", "dashboard.example", "", false},
		{"127.0.0.1:50000", "127.0.0.1:9701", "192.0.2.1", false},
	} {
		req := httptest.NewRequest(http.MethodGet, "/api/dashboard/v1/capabilities", nil)
		req.RemoteAddr, req.Host = c.remote, c.host
		if c.forwarded != "" {
			req.Header.Set("X-Forwarded-For", c.forwarded)
		}
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		if got := strings.Contains(rec.Body.String(), `"local_root":"`+dir+`"`); got != c.want {
			t.Errorf("%+v: local_root sent %v; %s", c, got, rec.Body.String())
		}
	}
}

func TestSessionsOfOneDay(t *testing.T) {
	srv := seedUsage(t, false)
	const api = "/api/dashboard/v1/sessions?day="
	day := time.Now().Add(-9 * time.Minute).Format("2006-01-02")
	if got := getJSON(t, srv, api+day).([]any); len(got) != 1 {
		t.Errorf("sessions of %s = %v", day, got)
	}
	if got := getJSON(t, srv, api+"2001-01-01").([]any); len(got) != 0 {
		t.Errorf("sessions of an empty day = %v", got)
	}
	if rec := do(t, srv.Handler(), http.MethodGet, api+"yesterday", nil, ""); rec.Code != http.StatusBadRequest {
		t.Errorf("bad day: %d", rec.Code)
	}
}
