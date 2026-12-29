package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/FreePeak/LeanKG/internal/auth"
	"github.com/FreePeak/LeanKG/internal/core"
	"github.com/FreePeak/LeanKG/internal/portfolioreg"
	"github.com/FreePeak/LeanKG/internal/store"
	"github.com/FreePeak/LeanKG/internal/telemetry"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// onlyDirs is a router whose grant check admits the named folders.
type onlyDirs struct {
	fakeRouter
	admit map[string]bool
}

func (r onlyDirs) AuthorizeAs(_ context.Context, dir string, _ func(string) bool) (string, error) {
	if r.admit[filepath.Base(dir)] {
		return dir, nil
	}
	return "", auth.ProjectDenied(dir)
}

// parentServer is a server over a folder that holds the two indexed
// repositories a and secretb, each with the given x.go.
func parentServer(t *testing.T, source string) (*Server, func(context.Context, string, string) (string, error)) {
	t.Helper()
	ctx := context.Background()
	t.Setenv("LEANKG_HOME", t.TempDir())
	t.Setenv("LEANKG_PORTFOLIO_DB", filepath.Join(t.TempDir(), "portfolio.db"))
	parent := filepath.Join(t.TempDir(), "parent")
	open := func(dir string) *core.Engine {
		t.Helper()
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		st, err := store.OpenBackend(ctx, store.OpenOptions{ProjectDir: dir, Engine: store.EngineSQLite, Mode: store.RW})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = st.Close() })
		if err := st.Migrate(ctx); err != nil {
			t.Fatal(err)
		}
		return core.New(st, core.Options{ProjectDir: dir})
	}
	for _, name := range []string{"a", "secretb"} {
		dir := filepath.Join(parent, name)
		eng := open(dir)
		if err := os.WriteFile(filepath.Join(dir, "x.go"), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := eng.Import(ctx, core.ImportRequest{Action: "repo", Path: dir}); err != nil {
			t.Fatal(err)
		}
		now := time.Now()
		if _, err := portfolioreg.Register(ctx, portfolioreg.Options{}, dir, "", 1, 1, &now); err != nil {
			t.Fatal(err)
		}
	}
	srv := New(open(parent))
	return srv, func(ctx context.Context, tool, arguments string) (string, error) {
		args, handle := json.RawMessage(arguments), srv.handleStatus
		if tool == core.ToolQuery {
			handle = srv.handleQuery
		}
		res, err := handle(ctx, &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Name: tool, Arguments: args}})
		if err != nil {
			return "", err
		}
		return res.Content[0].(*mcp.TextContent).Text, nil
	}
}

func TestQueryFromTheParentFolderKeepsTheGrant(t *testing.T) {
	ctx := context.Background()
	const search = `{"query":"Target"}`
	srv, call := parentServer(t, "package x\n\nfunc Target() {}\n")
	all, err := call(ctx, core.ToolQuery, search)
	if err != nil || !strings.Contains(all, "a/x.go:3 Target") || !strings.Contains(all, "secretb/x.go:3 Target") {
		t.Fatalf("%v\n%s", err, all)
	}

	limited := auth.WithAuth(ctx, auth.AuthContext{Role: auth.Viewer, Via: auth.ViaToken, Scopes: []string{"project:parent", "project:a"}})
	for _, router := range []bool{false, true} {
		if router {
			srv.SetProjectRouter(onlyDirs{admit: map[string]bool{"parent": true, "a": true}})
		}
		for _, tool := range []string{core.ToolQuery, core.ToolStatus} {
			out, err := call(limited, tool, search)
			if err != nil || strings.Contains(out, "secretb") || !strings.Contains(out, "a") || !strings.Contains(out, "only the projects this token reads") {
				t.Errorf("router=%v %s: %v\n%s", router, tool, err, out)
			}
		}
	}

	srv.SetProjectRouter(nil)
	aOnly := auth.WithAuth(ctx, auth.AuthContext{Role: auth.Viewer, Via: auth.ViaToken, Scopes: []string{"project:a"}})
	if out, err := call(aOnly, core.ToolQuery, search); err == nil || strings.Contains(out+err.Error(), "secretb") {
		t.Errorf("a grant without the parent: %v\n%s", err, out)
	}
}

// A cut answer counts and names what it left out, shows a row of every
// repository with a result, and names a budget that holds all of it.
func TestAnAnswerCutAcrossRepositories(t *testing.T) {
	ctx := context.Background()
	source := "package x\n\nfunc Target() {}\n"
	for i := range 40 {
		source += fmt.Sprintf("\nfunc CallerWithAQuiteLongName%02d() { Target() }\n", i)
	}
	_, call := parentServer(t, source)
	ask := func(budget string) string {
		t.Helper()
		out, err := call(ctx, core.ToolQuery, `{"query":"Target","action":"callers","args":{"token_budget":`+budget+`}}`)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	cut := ask("150")
	for _, want := range []string{"a/x.go:", "secretb/x.go:", "cut", "left out"} {
		if !strings.Contains(cut, want) {
			t.Errorf("missing %q in:\n%s", want, cut)
		}
	}
	suggested := regexp.MustCompile(`token_budget=(\d+)`).FindStringSubmatch(cut)
	if suggested == nil {
		t.Fatalf("no budget suggested:\n%s", cut)
	}
	whole := ask(suggested[1])
	if n := strings.Count(whole, "CallerWithAQuiteLongName39"); n < 2 || strings.Contains(whole, "cut") {
		t.Errorf("token_budget=%s does not hold the answer:\n%s", suggested[1], whole)
	}
}

// The mark of a parent folder's answer is the state its total line prints.
func TestParentFolderMarkIsTheTotalItPrints(t *testing.T) {
	_, call := parentServer(t, "package x\n\nfunc Target() {}\n\nfunc C() { Target() }\n")
	limited := auth.WithAuth(context.Background(), auth.AuthContext{Role: auth.Viewer, Via: auth.ViaToken, Scopes: []string{"project:parent", "project:a"}})
	for _, tc := range []struct {
		ctx                 context.Context
		query, total, marks string
	}{
		{limited, `{"action":"callees","query":"C"}`, "1 repository below: not verified (only", telemetry.MarkNotVerified},
		{context.Background(), `{"action":"callees","query":"C"}`, "2 repositories below: complete", telemetry.MarkComplete},
		{context.Background(), `{"action":"callers","query":"Nowhere"}`, "2 repositories below: complete", telemetry.MarkComplete},
	} {
		ctx, mark := telemetry.WithMarkSlot(tc.ctx)
		out, err := call(ctx, core.ToolQuery, tc.query)
		if err != nil || !strings.Contains(out, tc.total) || mark() != tc.marks {
			t.Errorf("%s: mark %q, want %q with %q: %v\n%s", tc.query, mark(), tc.marks, tc.total, err, out)
		}
	}
}
