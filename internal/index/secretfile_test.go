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

// A case- or normalization-insensitive filesystem opens one file under many
// spellings. Each spelling it answers to must be refused.
func TestSecretFileRefusesEverySpellingTheFilesystemOpens(t *testing.T) {
	dir := t.TempDir()
	for _, rel := range []string{"credentials.yaml", ".ssh/deploy", ".pgpass", "kubeconfig", "app.keystore", ".kube/config"} {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, spelled := range []string{
		"credential\u017f.yaml", // long s
		".\u017f\u017fh/deploy", // long s, twice
		".\u00dfh/deploy",       // sharp s
		".pgpa\u00df",           // sharp s
		"\u212aubeconfig",       // Kelvin sign
		"kubecon\ufb01g",        // fi ligature
		"app.key\ufb06ore",      // st ligature
		".\u212aube/config",     // Kelvin sign in a folder
		"CREDENTIALS.YAML",
	} {
		if !SecretPath(spelled) {
			t.Errorf("SecretPath(%q) = false", spelled)
		}
		abs := filepath.Join(dir, spelled)
		if _, err := os.Stat(abs); err == nil && !SecretFile(dir, spelled, abs) {
			t.Errorf("SecretFile(%q) = false and the filesystem opens it", spelled)
		}
	}
}

func TestSecretVariantsAndBackups(t *testing.T) {
	for _, p := range []string{
		"secrets.prod.yaml", "config/secrets.enc.yml", "secrets.local.json", "credentials.dev.toml",
		"certs/server.key.bak", "tls.pem.old", "id_rsa.orig", "keys/id_ed25519.bak", "secrets.yaml.bak",
	} {
		if !SecretPath(p) {
			t.Errorf("SecretPath(%q) = false, want true", p)
		}
	}
	for _, p := range []string{
		"internal/secrets.go", "secrets.test.ts", "secrets_manager.py", "secrets.go.orig",
		"main.go.bak", "README.md.old", "notes.orig",
	} {
		if SecretPath(p) {
			t.Errorf("SecretPath(%q) = true, want false", p)
		}
	}
}

// Editors and tools leave copies under more suffixes; templates, schemas and
// scanner settings named after secrets hold none.
func TestSecretEditorCopiesAndHarmlessNames(t *testing.T) {
	for _, p := range []string{
		"id_rsa~", "server.key.swp", ".secrets.yaml.swp", "deploy/.id_ed25519.swo", ".netrc.swp",
		"tls.pem.save", "server.key.bak.1", "credentials.yaml.old.2", "secrets.prod.yaml~",
		"secrets.en.prod.yaml", "secrets.qa.yaml", "secrets.us.json",
		// A country code looks like a language code, so neither is trusted.
		"secrets.de.yaml", "secrets.uk.yml", "credentials.fr.json", "locales/secrets.pt-BR.yml", "secrets.zh_CN.json",
	} {
		if !SecretPath(p) {
			t.Errorf("SecretPath(%q) = false, want true", p)
		}
	}
	for _, p := range []string{
		"secrets.example.yaml", "secrets.sample.json", "secrets.template.toml", "secrets.dist.yml",
		"secrets.schema.json", "secrets.scan.yaml",
		"secrets.example.yaml.bak", "secrets.go~", ".main.go.swp", "release.bak.1",
	} {
		if SecretPath(p) {
			t.Errorf("SecretPath(%q) = true, want false", p)
		}
	}
}
