package index

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/FreePeak/LeanKG/internal/setupcfg"
)

// The repository's leankg.yaml names the LSP command. A process that indexes
// content others push must not run it; a local run by hand still does.
func TestIndexRunsNoRepositoryNamedServerWhenForbidden(t *testing.T) {
	for _, tc := range []struct {
		env, value string
		ran        bool
	}{
		{ran: true},
		{env: setupcfg.NoRepoExecEnv, value: "1"},
		{env: setupcfg.WebhookSecretEnv, value: "x"},
		{env: setupcfg.ServeSetupEnv, value: "1"},
		{env: setupcfg.ServeSetupEnv, value: "false", ran: true},
	} {
		t.Run(tc.env+"="+tc.value, func(t *testing.T) {
			for _, k := range []string{setupcfg.NoRepoExecEnv, setupcfg.WebhookSecretEnv, setupcfg.ServeSetupEnv} {
				t.Setenv(k, "")
			}
			if tc.env != "" {
				t.Setenv(tc.env, tc.value)
			}
			dir, marker := t.TempDir(), filepath.Join(t.TempDir(), "ran")
			script := filepath.Join(dir, "server.sh")
			for name, content := range map[string]string{
				"server.sh":   "#!/bin/sh\n: > '" + marker + "'\n",
				"leankg.yaml": "lsp:\n  servers:\n    go:\n      command: " + script + "\n",
				"a.go":        "package a\n\nfunc A() {}\n",
			} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			st := openIndexStore(t)
			res, err := IndexDir(context.Background(), st, dir)
			if err != nil || res.Files == 0 {
				t.Fatalf("index: %+v, %v", res, err)
			}
			if _, err := os.Stat(marker); (err == nil) != tc.ran {
				t.Fatalf("server ran = %v, want %v", err == nil, tc.ran)
			}
		})
	}
}
