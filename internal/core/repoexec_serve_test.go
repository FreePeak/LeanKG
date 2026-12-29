package core_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/FreePeak/LeanKG/internal/core"
	"github.com/FreePeak/LeanKG/internal/projects"
	"github.com/FreePeak/LeanKG/internal/setupcfg"
	"github.com/FreePeak/LeanKG/internal/store"
)

// A server of several projects indexes files their owners push, marker
// settings or not, so it runs no server a project's leankg.yaml names. A
// single-project serve keeps its language servers.
func TestImportRunsNoRepositoryNamedServerOnAMultiProjectServer(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("LEANKG_HOME", t.TempDir())
	for _, k := range []string{setupcfg.NoRepoExecEnv, setupcfg.WebhookSecretEnv, setupcfg.ServeSetupEnv} {
		t.Setenv(k, "")
	}
	ctx := context.Background()
	for name, tc := range map[string]struct {
		extra   []string
		hosted  bool
		runtime bool
		ran     bool
	}{
		"single project":   {ran: true},
		"several":          {extra: []string{t.TempDir()}},
		"hosted":           {hosted: true},
		"added at runtime": {runtime: true},
	} {
		dir, marker := t.TempDir(), filepath.Join(t.TempDir(), "ran")
		for file, content := range map[string]string{
			"server.sh":   "#!/bin/sh\n: > '" + marker + "'\n",
			"leankg.yaml": "lsp:\n  servers:\n    go:\n      command: " + filepath.Join(dir, "server.sh") + "\n",
			"a.go":        "package a\n\nfunc A() {}\n",
		} {
			if err := os.WriteFile(filepath.Join(dir, file), []byte(content), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		router := projects.NewRouter(dir, projects.Config{ExtraDirs: tc.extra, Hosted: tc.hosted})
		if tc.runtime {
			if err := router.Add(t.TempDir()); err != nil {
				t.Fatal(err)
			}
		}
		st, err := store.OpenBackend(ctx, store.OpenOptions{DBPath: filepath.Join(dir, ".leankg", "leankg.db"), Mode: store.RW})
		if err != nil {
			t.Fatal(err)
		}
		if err := st.Migrate(ctx); err != nil {
			t.Fatal(err)
		}
		e := core.New(st, core.Options{ProjectDir: dir, Hosted: tc.hosted})
		if _, err := e.Import(ctx, core.ImportRequest{Action: "repo", Path: "."}); err != nil {
			t.Errorf("%s: import: %v", name, err)
		}
		if _, err := os.Stat(marker); (err == nil) != tc.ran {
			t.Errorf("%s: repository-named server ran = %v, want %v", name, err == nil, tc.ran)
		}
		e.Close()
		st.Close()
	}
}
