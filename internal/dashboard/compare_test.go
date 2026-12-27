package dashboard

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/FreePeak/LeanKG/internal/core"
	"github.com/FreePeak/LeanKG/internal/store"
	"github.com/FreePeak/LeanKG/internal/telemetry"
)

// compareServer serves a synthetic project and a ledger whose recorded answer
// lists one of the two ParseOrder call sites. The index also names a secret
// file and a link that leaves the project: plain search must open neither.
func compareServer(t *testing.T) *Server {
	t.Helper()
	eng, _, dir := shopProject(t)
	home := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("LEANKG_HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	ctx := context.Background()
	outside := filepath.Join(t.TempDir(), "outside.go")
	for path, body := range map[string]string{outside: "x := ParseOrder(outside)\n", filepath.Join(dir, "deploy.key"): "ParseOrder(secret)\n"} {
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(outside, filepath.Join(dir, "orders", "linked.go")); err != nil {
		t.Fatal(err)
	}
	rw, err := store.OpenBackend(ctx, store.OpenOptions{DBPath: filepath.Join(dir, ".leankg", "leankg.db"), Mode: store.RW})
	if err != nil {
		t.Fatal(err)
	}
	if err := rw.UpsertElements(ctx, []store.Element{
		{QualifiedName: "deploy.key::k", ElementType: "function", Name: "k", FilePath: "deploy.key", LineStart: 1},
		{QualifiedName: "orders/linked.go::l", ElementType: "function", Name: "l", FilePath: "orders/linked.go", LineStart: 1},
	}); err != nil {
		t.Fatal(err)
	}
	_ = rw.Close()

	st, err := telemetry.OpenStore(ctx, home, false)
	if err != nil {
		t.Fatal(err)
	}
	call := func(id, action, query, body string) telemetry.CallEvent {
		c := telemetry.CallEvent{ID: id, TS: time.Now().Add(-time.Minute), Method: telemetry.MethodToolsCall, Tool: "query", Action: action,
			Project: dir, SessionID: "claude-code:s1", Outcome: "ok", BodyRedacted: body, OutTokensPost: 40}
		if query != "" {
			c.ArgsRedacted = `{"action":"` + action + `","query":"` + query + `"}`
		}
		c.ClientName = "claude-code"
		return c
	}
	alone := func(c telemetry.CallEvent) telemetry.CallEvent {
		c.SessionID = "claude-code:" + c.ID
		return c
	}
	if err := st.InsertCalls(ctx, []telemetry.CallEvent{
		call("recorded", "callers", "ParseOrder", `{"resolved":true,"callers":["orders/handler.go::Create"],"sites":["orders/handler.go:4 orders/handler.go::Create 0.9"],"total_sites":1}`),
		call("unrecorded", "callers", "ParseOrder", ""),
		call("noquery", "callers", "", ""),
		call("callees", "callees", "Create", ""),
		// Recorded answers in sessions of their own: one names a place no
		// plain search finds, one names both real call sites.
		alone(call("ghost", "callers", "NoSuchSymbol", `{"resolved":true,"sites":["orders/handler.go:4 x 0.9"],"total_sites":1}`)),
		alone(call("agreed", "callers", "ParseOrder", `{"resolved":true,"sites":["orders/handler.go:4 x 0.9","orders/handler_test.go:5 y 0.9"],"total_sites":2}`)),
	}); err != nil {
		t.Fatal(err)
	}
	_ = st.Close()
	srv, err := New(Options{Home: home, UserHome: t.TempDir(), Dirs: func() []string { return []string{dir} },
		Open: func(context.Context, string) (Code, func(), error) { return eng, func() {}, nil }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.led.close)
	var _ Code = (*core.Engine)(nil)
	return srv
}

func TestCompareWithPlainSearch(t *testing.T) {
	srv := compareServer(t)
	const api = "/api/dashboard/v1/calls/"
	got := getJSON(t, srv, api+"recorded/compare").(map[string]any)
	sameShape(t, "compare", contract(t, "compare"), any(got))
	found := map[string][2]bool{}
	for _, r := range got["rows"].([]any) {
		m := r.(map[string]any)
		found[m["path"].(string)] = [2]bool{m["leankg"].(bool), m["plain"].(bool)}
	}
	want := map[string][2]bool{"orders/handler.go": {true, true}, "orders/handler_test.go": {false, true}}
	if len(found) != len(want) || found["orders/handler.go"] != want["orders/handler.go"] || found["orders/handler_test.go"] != want["orders/handler_test.go"] {
		t.Errorf("rows %v, want %v (no definition, comment, secret or outside file)", found, want)
	}
	if got["basis"] != "call sites" || got["leankg"].(map[string]any)["source"] != "recorded" || num(got, "plain", "found") != 2 || num(got, "noise_lines") < 2 {
		t.Errorf("compare %v", got)
	}
	again := getJSON(t, srv, api+"unrecorded/compare").(map[string]any)
	if again["leankg"].(map[string]any)["source"] != "run again" || num(again, "leankg", "found") == 0 {
		t.Errorf("run again: %v", again["leankg"])
	}
	for path, code := range map[string]int{"noquery": http.StatusUnprocessableEntity, "callees": http.StatusUnprocessableEntity, "nope": http.StatusNotFound} {
		if rec := do(t, srv.Handler(), http.MethodGet, api+path+"/compare", nil, ""); rec.Code != code {
			t.Errorf("%s: %d, want %d %s", path, rec.Code, code, rec.Body.String())
		}
	}
	if !strings.Contains(got["plain"].(map[string]any)["pattern"].(string), "ParseOrder") {
		t.Errorf("pattern %v", got["plain"])
	}
}

// A comparison is shown on its own page only: it saves nothing and changes no
// verdict and no total.
func TestCompareChangesNoStatistic(t *testing.T) {
	srv := compareServer(t)
	read := func() string {
		var out []string
		for _, p := range []string{"overview", "sessions", "sessions/claude-code:s1", "sessions/claude-code:ghost", "sessions/claude-code:agreed"} {
			b, err := json.Marshal(getJSON(t, srv, "/api/dashboard/v1/"+p))
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, string(b))
		}
		// The age of the index moves with the clock.
		return regexp.MustCompile(`"unit":"days","value":[0-9.e-]+`).ReplaceAllString(strings.Join(out, "\n"), "")
	}
	before := read()
	for _, id := range []string{"recorded", "unrecorded", "ghost", "agreed"} {
		getJSON(t, srv, "/api/dashboard/v1/calls/"+id+"/compare")
	}
	if after := read(); after != before {
		t.Errorf("a comparison changed a report:\nbefore %s\nafter  %s", before, after)
	}
}

// The search judges whole lines; only what is shown is cut.
func TestCompareJudgesTheWholeLine(t *testing.T) {
	srv := compareServer(t)
	long := "package orders\n\nfunc Late() { _ = \"" + strings.Repeat("x", 600) + "\"; ParseOrder(nil) }\n"
	if err := os.WriteFile(filepath.Join(srv.opts.Dirs()[0], "orders", "handler_test.go"), []byte(long), 0o600); err != nil {
		t.Fatal(err)
	}
	got := getJSON(t, srv, "/api/dashboard/v1/calls/recorded/compare").(map[string]any)
	for _, r := range got["rows"].([]any) {
		m := r.(map[string]any)
		if m["path"] != "orders/handler_test.go" {
			continue
		}
		if m["plain"] != true || m["leankg"] != false || len(m["text"].(string)) > plainTextCap+3 {
			t.Errorf("row %v", m)
		}
		return
	}
	t.Errorf("a call past column %d was not found: %v", plainTextCap, got["plain"])
}

// A comparison costs work, so no other site may start one,
// though a GET needs no preflight. A script that is no browser still may.
func TestCompareNeedsTheSameOrigin(t *testing.T) {
	srv := compareServer(t)
	const path = "/api/dashboard/v1/calls/recorded/compare"
	for name, c := range map[string]struct {
		hdr  map[string]string
		want int
	}{
		"cross site image":   {map[string]string{"Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "no-cors"}, http.StatusForbidden},
		"other local port":   {map[string]string{"Sec-Fetch-Site": "same-site"}, http.StatusForbidden},
		"foreign origin":     {map[string]string{"Origin": "http://evil.example"}, http.StatusForbidden},
		"foreign referrer":   {map[string]string{"Referer": "http://evil.example/page"}, http.StatusForbidden},
		"the dashboard":      {map[string]string{"Sec-Fetch-Site": "same-origin"}, http.StatusOK},
		"typed in by a user": {map[string]string{"Sec-Fetch-Site": "none"}, http.StatusOK},
		"not a browser":      {nil, http.StatusOK},
	} {
		if rec := do(t, srv.Handler(), http.MethodGet, path, c.hdr, ""); rec.Code != c.want {
			t.Errorf("%s: %d, want %d %s", name, rec.Code, c.want, rec.Body.String())
		}
	}
}

// A look-up that cannot be compared says so on the session page, in the words
// the comparison would answer with, so the page does not ask.
func TestSessionPageSaysWhatCannotBeCompared(t *testing.T) {
	srv := compareServer(t)
	page := getJSON(t, srv, "/api/dashboard/v1/sessions/claude-code:s1").(map[string]any)
	seen := 0
	for _, l := range page["lookups"].([]any) {
		m := l.(map[string]any)
		id := m["id"].(string)
		why, _ := m["no_compare"].(string)
		rec := do(t, srv.Handler(), http.MethodGet, "/api/dashboard/v1/calls/"+id+"/compare", nil, "")
		if (why == "") != (rec.Code == http.StatusOK) || why != "" && !strings.Contains(rec.Body.String(), why) {
			t.Errorf("%s: no_compare %q, compare answers %d %s", id, why, rec.Code, rec.Body.String())
		}
		seen++
	}
	if seen != 4 {
		t.Errorf("%d look-ups, want the 4 of the session", seen)
	}
}
