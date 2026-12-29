package main

import "testing"

// TestIndexingCommandsHaveTheMemoryCeiling: every command that indexes a
// repository and ends does so under the ceiling.
func TestIndexingCommandsHaveTheMemoryCeiling(t *testing.T) {
	t.Setenv("LEANKG_HOME", t.TempDir())
	t.Setenv("LEANKG_PORTFOLIO_DB", t.TempDir()+"/portfolio.db")
	t.Setenv("LEANKG_WORKSPACE_DIR", "")
	t.Setenv("LEANKG_PROJECT_DIRS", t.TempDir())
	t.Setenv("LEANKG_REPOS", "")
	t.Setenv("LEANKG_CLONE_ROOT", t.TempDir()) // else setup marks this package folder
	guarded := 0
	old := guardIndexRun
	guardIndexRun = func() func() { guarded++; return func() {} }
	t.Cleanup(func() { guardIndexRun = old })

	for name, run := range map[string]func() error{
		"index":   func() error { return cmdIndex(t.Context(), []string{t.TempDir()}) },
		"refresh": func() error { return cmdRefresh(t.Context(), []string{"--project", t.TempDir()}) },
		"setup":   func() error { return cmdSetup(t.Context(), []string{"--index"}) },
	} {
		guarded = 0
		if err := run(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if guarded != 1 {
			t.Errorf("%s: put the ceiling on %d times, want once", name, guarded)
		}
	}
}
