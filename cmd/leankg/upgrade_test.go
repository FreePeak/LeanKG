package main

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/FreePeak/LeanKG/internal/gitobj/gittest"
	"github.com/FreePeak/LeanKG/internal/portfolioreg"
	"github.com/FreePeak/LeanKG/internal/store"
)

// A run over many repositories rebuilds a registry of an older leankg and
// keeps its rows, as `leankg index <dir>` does.
func TestIndexManyOverARegistryOfAnOlderLeanKG(t *testing.T) {
	gittest.SkipWithoutGit(t)
	ctx := context.Background()
	for _, verb := range []string{"--repos", "--all"} {
		t.Run(verb, func(t *testing.T) {
			suite := t.TempDir()
			dir := filepath.Join(suite, "amber")
			gittest.WriteFile(t, dir, "a.go", "package a\n\nfunc A() {}\n")
			gittest.Git(t, dir, "init", "-q")
			gittest.Git(t, dir, "add", ".")
			gittest.Git(t, dir, "commit", "-qm", "init")
			path := filepath.Join(t.TempDir(), "portfolio.db")
			t.Setenv("LEANKG_PORTFOLIO_DB", path)
			st, err := store.OpenBackend(ctx, store.OpenOptions{DBPath: path, Engine: store.EngineSQLite, Mode: store.RW})
			if err != nil {
				t.Fatal(err)
			}
			if err := st.(*store.Store).MigrateBefore(ctx, 25); err != nil {
				t.Fatal(err)
			}
			kept := filepath.Join(t.TempDir(), "kept")
			if err := st.ProjectUpsert(ctx, store.ProjectRecord{Dir: kept, Name: "kept", RegisteredAt: "2026-01-01T00:00:00Z", ElementCount: 1, FileCount: 1}); err != nil {
				t.Fatal(err)
			}
			if err := st.Close(); err != nil {
				t.Fatal(err)
			}
			args := []string{"--no-embed", verb}
			if verb == "--repos" {
				args = append(args, suite)
			}
			if err := cmdIndex(ctx, args); err != nil {
				t.Fatalf("index %s: %v", verb, err)
			}
			rows, err := portfolioreg.Projects(ctx, portfolioreg.Options{})
			if err != nil {
				t.Fatal(err)
			}
			names := map[string]bool{}
			for _, p := range rows {
				names[p.Name] = true
			}
			if !names["kept"] || verb == "--repos" && !names["amber"] {
				t.Fatalf("registered after index %s: %v", verb, names)
			}
		})
	}
}
