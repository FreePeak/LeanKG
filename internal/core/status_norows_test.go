package core

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/FreePeak/LeanKG/internal/store"
)

// TestStatusOfAProjectWithoutRows pins that status of a project the shared
// store holds nothing for (never indexed, never migrated: a routed read) is a
// normal answer, not "sql: no rows in result set".
func TestStatusOfAProjectWithoutRows(t *testing.T) {
	ctx := context.Background()
	db := filepath.Join(t.TempDir(), "leankg.db")
	open := func(projectDir string) store.Backend {
		st, err := store.OpenBackend(ctx, store.OpenOptions{ProjectDir: projectDir, DBPath: db, Mode: store.RW})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = st.Close() })
		return st
	}
	if err := open(t.TempDir()).Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()

	out, err := New(open(dir), Options{ProjectDir: dir}).Status(ctx)
	if err != nil {
		t.Fatalf("status of a project without rows: %v", err)
	}
	if out["elements"] != 0 || out["freshness"] != store.FreshnessCold || out["healthy"] != true {
		t.Fatalf("status = elements %v, freshness %v, healthy %v; want 0, cold, true", out["elements"], out["freshness"], out["healthy"])
	}
}
