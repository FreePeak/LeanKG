package core

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/store"
)

// No path a caller can name may hand out a secret-bearing project file.
func TestSecretFilesAreNotReadOrImported(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	st, err := store.OpenBackend(ctx, store.OpenOptions{DBPath: filepath.Join(root, ".leankg", "leankg.db"), Mode: store.RW})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	e := New(st, Options{ProjectDir: root})
	for name, body := range map[string]string{
		".env": "LEANKG_ADMIN_PASSWORD=canary-pass\n", ".git/config": "canary-pass\n",
		".github/workflows/ci.yml": "name: ci\n",
	} {
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for link, to := range map[string]string{"notes.md": ".env", "abs.md": filepath.Join(root, ".env"), "meta": ".git"} {
		if err := os.Symlink(to, filepath.Join(root, link)); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{".env", "./.env", filepath.Join(root, ".env"), "notes.md", "abs.md", ".git/config", "meta/config"} {
		for name, call := range map[string]func() (any, error){
			"query compress": func() (any, error) { return e.Query(ctx, QueryRequest{Action: "compress", Query: path}) },
			"import read":    func() (any, error) { return e.Import(ctx, ImportRequest{Action: "read", Path: path}) },
			"import prd":     func() (any, error) { return e.Import(ctx, ImportRequest{Action: "prd", Path: path}) },
		} {
			out, err := call()
			raw, _ := json.Marshal(out)
			if err == nil || !strings.Contains(err.Error(), "secrets") || strings.Contains(string(raw), "canary-pass") {
				t.Errorf("%s %q: err=%v out=%s, want the secret-file refusal", name, path, err, raw)
			}
		}
	}
	if _, err := e.Query(ctx, QueryRequest{Action: "compress", Query: ".github/workflows/ci.yml"}); err != nil {
		t.Fatalf("an ordinary dot file must stay readable: %v", err)
	}
}
