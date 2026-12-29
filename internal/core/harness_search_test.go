package core

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/auth"
	"github.com/FreePeak/LeanKG/internal/ccmemory"
	"github.com/FreePeak/LeanKG/internal/errs"
	"github.com/FreePeak/LeanKG/internal/harnessdocs"
)

// newHarnessEngine is newRecallEngine with one user-level skill indexed.
func newHarnessEngine(t *testing.T) *actionFixture {
	t.Helper()
	t.Setenv("LEANKG_HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	f, home := newRecallEngine(t, true, nil)
	skill := filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), "skills", "tabs-style", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(skill), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(skill, []byte("---\nname: tabs-style\ndescription: How to indent with tabs.\n---\nUse tabs.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := harnessdocs.Sync(context.Background(), harnessdocs.SyncOptions{Home: home, Wait: true}); err != nil {
		t.Fatalf("harness sync: %v", err)
	}
	return f
}

func harnessQuery(ctx context.Context, e *Engine, query string, args map[string]any) (map[string]any, error) {
	a := map[string]any{"command": "harness_search", "cwd": recallRepoB}
	for k, v := range args {
		a[k] = v
	}
	return e.Query(ctx, QueryRequest{Action: "memory", Query: query, Args: a})
}

func TestHarnessSearchReturnsFilesAndMemoryInTheirOwnGroups(t *testing.T) {
	f := newHarnessEngine(t)
	out, err := harnessQuery(context.Background(), f.e, "tabs", nil)
	if err != nil {
		t.Fatal(err)
	}
	rows, ok := out["results"].([]harnessdocs.Result)
	if !ok || len(rows) != 1 || rows[0].Name != "tabs-style" || rows[0].Kind != "skill" {
		t.Fatalf("results = %#v", out["results"])
	}
	if out["note"] != harnessdocs.DataNote {
		t.Errorf("note = %v", out["note"])
	}
	mem, ok := out["memory"].(ccmemory.RecallResult)
	if !ok || mem.Count == 0 {
		t.Fatalf("memory group = %#v", out["memory"])
	}
}

func TestHarnessSearchKindsSelectTheGroups(t *testing.T) {
	f := newHarnessEngine(t)
	out, err := harnessQuery(context.Background(), f.e, "tabs", map[string]any{"kinds": []any{"skill"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, has := out["memory"]; has || out["count"] != 1 {
		t.Errorf("kinds=skill: %v", out)
	}
	out, err = harnessQuery(context.Background(), f.e, "tabs", map[string]any{"kinds": []any{"memory"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, has := out["memory"]; !has || out["count"] != 0 {
		t.Errorf("kinds=memory: %v", out)
	}
	if _, err := harnessQuery(context.Background(), f.e, "tabs", map[string]any{"kinds": []any{"plugin"}}); err == nil {
		t.Error("an unknown kind was accepted")
	}
	out, err = harnessQuery(context.Background(), f.e, "tabs", map[string]any{"harness": "antigravity", "kinds": []any{"skill"}})
	if err != nil || out["count"] != 0 {
		t.Errorf("harness filter: %v, %v", out, err)
	}
}

func TestHarnessSearchHasTheAgentRecallPermissions(t *testing.T) {
	f := newHarnessEngine(t)
	ctx := auth.WithAuth(context.Background(), auth.AuthContext{Role: auth.Viewer, Via: auth.ViaToken, Scopes: []string{"project:repo-alpha"}})
	_, err := f.e.QueryAnswer(ctx, QueryRequest{Action: "memory", Query: "tabs", Args: map[string]any{"command": "harness_search"}})
	var e *errs.Error
	if !errors.As(err, &e) || e.Entry.Code != errs.PermissionDenied.Code {
		t.Fatalf("limited token: err = %v", err)
	}
	if _, err := harnessQuery(context.Background(), f.e, "tabs", map[string]any{"cwd": "relative"}); err == nil || !strings.Contains(err.Error(), "absolute directory path") {
		t.Errorf("relative cwd: %v", err)
	}
	// A server that does not serve central memory (hosted) serves no index.
	hosted := New(f.st, Options{Memory: f.mem, ProjectDir: f.project})
	if _, err := harnessQuery(context.Background(), hosted, "tabs", nil); err == nil || !strings.Contains(err.Error(), "not configured") {
		t.Errorf("hosted: %v", err)
	}
}
