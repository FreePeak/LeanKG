package mcp

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/FreePeak/LeanKG/internal/auth"
	"github.com/FreePeak/LeanKG/internal/core"
	"github.com/FreePeak/LeanKG/internal/portfolioreg"
	"github.com/FreePeak/LeanKG/internal/store"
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

func TestQueryFromTheParentFolderKeepsTheGrant(t *testing.T) {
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
		if err := os.WriteFile(filepath.Join(dir, "x.go"), []byte("package x\n\nfunc Target() {}\n"), 0o644); err != nil {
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
	call := func(ctx context.Context, tool string) (string, error) {
		args := json.RawMessage(`{}`)
		handle := srv.handleStatus
		if tool == core.ToolQuery {
			args, handle = json.RawMessage(`{"query":"Target"}`), srv.handleQuery
		}
		res, err := handle(ctx, &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Name: tool, Arguments: args}})
		if err != nil {
			return "", err
		}
		return res.Content[0].(*mcp.TextContent).Text, nil
	}

	all, err := call(ctx, core.ToolQuery)
	if err != nil || !strings.Contains(all, "a/x.go:3 Target") || !strings.Contains(all, "secretb/x.go:3 Target") {
		t.Fatalf("%v\n%s", err, all)
	}

	limited := auth.WithAuth(ctx, auth.AuthContext{Role: auth.Viewer, Via: auth.ViaToken, Scopes: []string{"project:parent", "project:a"}})
	for _, router := range []bool{false, true} {
		if router {
			srv.SetProjectRouter(onlyDirs{admit: map[string]bool{"parent": true, "a": true}})
		}
		for _, tool := range []string{core.ToolQuery, core.ToolStatus} {
			out, err := call(limited, tool)
			if err != nil || strings.Contains(out, "secretb") || !strings.Contains(out, "a") || !strings.Contains(out, "not verified") {
				t.Errorf("router=%v %s: %v\n%s", router, tool, err, out)
			}
		}
	}

	srv.SetProjectRouter(nil)
	aOnly := auth.WithAuth(ctx, auth.AuthContext{Role: auth.Viewer, Via: auth.ViaToken, Scopes: []string{"project:a"}})
	if out, err := call(aOnly, core.ToolQuery); err == nil || strings.Contains(out+err.Error(), "secretb") {
		t.Errorf("a grant without the parent: %v\n%s", err, out)
	}
}
