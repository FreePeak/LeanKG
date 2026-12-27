package core

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/FreePeak/LeanKG/internal/auth"
	"github.com/FreePeak/LeanKG/internal/ccmemory"
	"github.com/FreePeak/LeanKG/internal/errs"
)

// writeEngine is a serve engine with central memory wired, on a home that has
// no central root and no Claude Code memory yet.
func writeEngine(t *testing.T) *actionFixture {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv("LEANKG_MEMORY_EXCLUDE_FILE", filepath.Join(home, "absent"))
	f := newActionFixture(t)
	handle := ccmemory.NewHandle(home, nil)
	t.Cleanup(func() { _ = handle.Close() })
	// No markdown memory layer: the write commands do not need one.
	f.e = New(f.st, Options{ProjectDir: f.project, AgentMemory: handle})
	return f
}

func importMemory(ctx context.Context, e *Engine, req ImportRequest) (map[string]any, error) {
	req.Action = "memory"
	return e.Import(ctx, req)
}

func TestImportRememberSupersedeForgetThenRecall(t *testing.T) {
	f := writeEngine(t)
	ctx := context.Background()

	// Top-level fields, as the schema advertises them.
	out, err := importMemory(ctx, f.e, ImportRequest{Command: "remember", Name: "deploy-day", Type: "project",
		Description: "Deploy day", Content: "kumquat deploys happen on Monday."})
	if err != nil {
		t.Fatal(err)
	}
	if out["scope"] != "project" || out["id"] == "" || out["command"] != "remember" {
		t.Fatalf("remember = %v", out)
	}
	recalled := func() map[string]ccmemory.RecalledMemory {
		rows := map[string]ccmemory.RecalledMemory{}
		for _, r := range recallRows(t, recallOKQuery(t, f.e, "kumquat", nil)) {
			rows[r.Name] = r
		}
		return rows
	}
	got := recalled()["deploy-day"]
	if got.ID != out["id"] || got.Kind != "project" || got.Description != "Deploy day" {
		t.Fatalf("recalled = %+v", got)
	}

	// Fields under args work the same.
	if _, err := importMemory(ctx, f.e, ImportRequest{Command: "supersede", Args: map[string]any{
		"old": "deploy-day", "name": "deploy-day-2", "content": "kumquat deploys happen on Tuesday.",
	}}); err != nil {
		t.Fatal(err)
	}
	if rows := recalled(); len(rows) != 1 || rows["deploy-day-2"].ID == "" {
		t.Fatalf("after supersede = %+v", rows)
	}

	if _, err := importMemory(ctx, f.e, ImportRequest{Command: "forget", Name: "deploy-day-2"}); err != nil {
		t.Fatal(err)
	}
	if rows := recalled(); len(rows) != 0 {
		t.Fatalf("after forget = %+v", rows)
	}
}

func TestImportRememberPermissions(t *testing.T) {
	f := writeEngine(t)
	req := ImportRequest{Command: "remember", Name: "n", Type: "user", Content: "kumquat"}
	denied := map[string]auth.AuthContext{
		"viewer":        {Role: auth.Viewer, Via: auth.ViaToken},
		"project grant": {Role: auth.Contributor, Via: auth.ViaToken, Scopes: []string{"project:repo-alpha"}},
		"org scope":     {Role: auth.Admin, Via: auth.ViaToken, OrgID: "org-placeholder"},
	}
	for name, ac := range denied {
		_, err := importMemory(auth.WithAuth(context.Background(), ac), f.e, req)
		var e *errs.Error
		if !errors.As(err, &e) || e.Entry.Code != errs.PermissionDenied.Code {
			t.Errorf("%s: err = %v, want %s", name, err, errs.PermissionDenied.Code)
		}
	}
	// A hosted server is wired with no central memory.
	hosted := New(f.st, Options{ProjectDir: f.project, Hosted: true})
	if _, err := importMemory(context.Background(), hosted, req); err == nil {
		t.Error("hosted: want a refusal")
	}
	home, _ := os.UserHomeDir()
	if _, err := os.Stat(filepath.Join(home, ".leankg")); !os.IsNotExist(err) {
		t.Errorf("a refused write created the central tree: %v", err)
	}
	ok := auth.WithAuth(context.Background(), auth.AuthContext{Role: auth.Contributor, Via: auth.ViaToken})
	if _, err := importMemory(ok, f.e, req); err != nil {
		t.Errorf("contributor: %v", err)
	}
	relative := req
	relative.Cwd = "repo-beta"
	if _, err := importMemory(context.Background(), f.e, relative); err == nil {
		t.Error("relative cwd: want a refusal")
	}
}
