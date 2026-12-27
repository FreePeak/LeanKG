package index

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestSecretPath(t *testing.T) {
	for _, p := range []string{
		".env", ".ENV", ".env.local", "deploy/prod.env", ".envrc", "a/../.Env",
		".git/config", "sub/.GIT/HEAD", ".leankg", ".leankg/leankg.db", ".leankg/leankg.yaml",
		".leankg/ontology/../leankg.yaml", ".leankg_backup/x", "data/leankg.db-wal",
		"certs/server.KEY", "tls.pem", "id_ed25519", ".netrc", ".npmrc", ".git-credentials", ".mcp.json",
		"credentials.json", "config/secrets.yaml", "app/src/main/res/values/secrets.xml",
		"service-account-prod.json", ".docker/config.json", ".claude/settings.local.json", "infra/prod.tfvars",
	} {
		if !SecretPath(p) {
			t.Errorf("SecretPath(%q) = false, want true", p)
		}
	}
	for _, p := range []string{
		"README.md", ".github/workflows/ci.yml", ".golangci.yml", ".gitignore", ".env.example",
		"internal/auth/secrets.go", "src/credentials.ts", "id_ed25519.pub", "environment.go",
		".leankg/ontology/concepts.yaml", ".leankg/memory/MEMORY.md", "leankg.yaml", "docs/keys.md",
	} {
		if SecretPath(p) {
			t.Errorf("SecretPath(%q) = true, want false", p)
		}
	}
}

// A secret-named file with an indexable extension never enters the store, so
// no search can answer with its content.
func TestIndexLeavesSecretFilesOut(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{
		"main.go":                    "package main\n\nfunc main() {}\n",
		"app/res/values/secrets.xml": "<resources><string name=\"api\">canary</string></resources>\n",
	} {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var res Result
	cands, err := walkCandidates(context.Background(), dir, staticOwner, &res)
	if err != nil {
		t.Fatal(err)
	}
	if len(cands) != 1 || cands[0].rel != "main.go" {
		t.Fatalf("walk candidates = %+v, want main.go only", cands)
	}
	if Indexable("app/res/values/secrets.xml", 10) {
		t.Fatal("a secret file is indexable from HEAD")
	}
}
