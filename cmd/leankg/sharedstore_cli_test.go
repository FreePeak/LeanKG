package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/FreePeak/LeanKG/internal/store"
)

// TestDefaultStoreIsShared pins the built-in default at the CLI boundary: a
// plain 'leankg index' writes the shared $LEANKG_HOME/leankg.db, not a store
// under the project. The package's TestMain pins the legacy layout for the
// other tests, so this case supplies its own child environment.
func TestDefaultStoreIsShared(t *testing.T) {
	bin := cliBinary(t)
	_ = bin
	home := t.TempDir()
	project := t.TempDir()
	if err := os.WriteFile(filepath.Join(project, "main.go"), []byte("package main\n\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	env := []string{
		"LEANKG_HOME=" + home,
		store.StoreLayoutEnv + "=",
		store.StandalonePathEnv + "=",
	}
	_, stderr, code := runCLIWith(t, project, env, "index", project, "--no-embed")
	if code != 0 {
		t.Fatalf("index exited %d: %s", code, stderr)
	}
	if _, err := os.Stat(filepath.Join(home, "leankg.db")); err != nil {
		t.Fatalf("shared store missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(project, ".leankg", "leankg.db")); !os.IsNotExist(err) {
		t.Fatalf("project store created despite the shared default (stat err %v)", err)
	}
}
