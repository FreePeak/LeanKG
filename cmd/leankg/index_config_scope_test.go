package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/FreePeak/LeanKG/internal/gitobj/gittest"
	"github.com/FreePeak/LeanKG/internal/setupcfg"
)

// Indexing another directory reads and writes that directory's setup config,
// never the one of the project the command runs in.
func TestIndexOtherPathLeavesTheCwdConfig(t *testing.T) {
	for name, body := range map[string]string{
		"unversioned": `{"setup":"auto","embed":false}`,
		"versioned":   `{"setup":"auto","embed":false,"config_version":2}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			t.Setenv("LEANKG_HOME", t.TempDir())
			cwd, other := t.TempDir(), t.TempDir()
			gittest.WriteFile(t, filepath.Join(cwd, ".leankg"), "config.json", body)
			gittest.WriteFile(t, other, "a.go", "package a\n\nfunc A() {}\n")
			t.Chdir(cwd)
			if err := cmdIndex(t.Context(), []string{"--no-embed", "--manual", other}); err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(setupcfg.PathFor(cwd))
			if err != nil || string(got) != body {
				t.Errorf("config of the current directory = %q, %v; want it unchanged", got, err)
			}
			if cfg, _ := setupcfg.Load(other); cfg.Setup == nil || *cfg.Setup != setupcfg.ModeManual {
				t.Errorf("config of the indexed directory = %+v, want setup manual", cfg)
			}
		})
	}
}
