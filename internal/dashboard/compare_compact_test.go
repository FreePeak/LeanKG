package dashboard

// The comparison of a look-up the agent got in the compact form: what it lists
// and what it cost are those of that text.

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/FreePeak/LeanKG/internal/core"
	leankgmcp "github.com/FreePeak/LeanKG/internal/mcp"
	"github.com/FreePeak/LeanKG/internal/telemetry"
)

type onlyCalls struct {
	telemetry.Recorder
	calls chan telemetry.CallEvent
}

func (onlyCalls) Level() telemetry.Level { return telemetry.Bodies }
func (r onlyCalls) RecordCall(c telemetry.CallEvent) {
	if c.Tool == "query" {
		r.calls <- c
	}
}

// recordCallers asks the MCP query tool who calls ParseOrder and returns the
// row the server recorded for that answer.
func recordCallers(t *testing.T, eng *core.Engine) telemetry.CallEvent {
	t.Helper()
	ctx := context.Background()
	rec := onlyCalls{Recorder: telemetry.Nop{}, calls: make(chan telemetry.CallEvent, 1)}
	srv := leankgmcp.New(eng)
	srv.SetRecorder(rec)
	hs := httptest.NewServer(srv.HTTPHandler())
	t.Cleanup(hs.Close)
	session, err := mcp.NewClient(&mcp.Implementation{Name: "claude-code", Version: "1"}, nil).
		Connect(ctx, &mcp.StreamableClientTransport{Endpoint: hs.URL}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "query", Arguments: map[string]any{"action": "callers", "query": "ParseOrder"}})
	if err != nil || res.IsError {
		t.Fatalf("query: %v %+v", err, res)
	}
	return <-rec.calls
}

func TestCompareReportsTheTokensOfTheCompactAnswer(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("LEANKG_HOME", t.TempDir())
	eng, _, dir := shopProject(t)
	home := t.TempDir()
	recorded := recordCallers(t, eng)
	if strings.HasPrefix(recorded.BodyRedacted, "{") || recorded.OutTokensPost == 0 {
		t.Fatalf("not a compact answer: %d %q", recorded.OutTokensPost, recorded.BodyRedacted)
	}
	row := func(id string, change func(*telemetry.CallEvent)) telemetry.CallEvent {
		c := recorded
		c.ID, c.Project, c.SessionID = id, dir, "claude-code:"+id
		change(&c)
		return c
	}
	ctx := context.Background()
	st, err := telemetry.OpenStore(ctx, home, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.InsertCalls(ctx, []telemetry.CallEvent{
		row("kept", func(*telemetry.CallEvent) {}),
		row("lost", func(c *telemetry.CallEvent) { c.BodyRedacted = "" }),
		row("uncounted", func(c *telemetry.CallEvent) { c.BodyRedacted, c.OutTokensPost = "", 0 }),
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

	for id, want := range map[string]struct {
		source string
		tokens int64
	}{
		"kept":      {sourceSaved, recorded.OutTokensPost},
		"lost":      {sourceAgain, recorded.OutTokensPost},
		"uncounted": {sourceAgain, int64(len(recorded.BodyRedacted) / 4)},
	} {
		got := getJSON(t, srv, "/api/dashboard/v1/calls/"+id+"/compare").(map[string]any)
		side := got["leankg"].(map[string]any)
		if side["source"] != want.source || int64(num(got, "leankg", "tokens")) != want.tokens || num(got, "leankg", "found") != 2 {
			t.Errorf("%s: %v, want %s, %d tokens and both call sites\n%s", id, side, want.source, want.tokens, recorded.BodyRedacted)
		}
	}
}
