package core

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/setupcfg"
)

// ast-grep reads the checkout itself, so its hits pass the secret-file filter
// before a caller sees them.
func TestPatternHitsFromSecretFilesAreDropped(t *testing.T) {
	for _, k := range []string{setupcfg.NoRepoExecEnv, setupcfg.WebhookSecretEnv, setupcfg.ServeSetupEnv} {
		t.Setenv(k, "")
	}
	e, _ := newEngine(t)
	root := t.TempDir()
	e.projectDir = root
	if err := os.WriteFile(filepath.Join(root, ".env"), []byte("canary-pass\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(".env", filepath.Join(root, "linked.go")); err != nil {
		t.Fatal(err)
	}
	hit := func(file, text string) string {
		return `{"file":"` + file + `","range":{"start":{"line":0,"column":0},"end":{"line":0,"column":1}},"text":"` + text + `"}`
	}
	matches := "[" + strings.Join([]string{
		hit(filepath.Join(root, "config/secrets.json"), "canary-absolute"),
		hit("linked.go", "canary-link"),
		hit(".env", "canary-relative"),
		hit("main.go", "func kept()"),
	}, ",") + "]"
	stubAstGrepMatches(&actionFixture{t: t, root: t.TempDir()}, matches)
	resp, err := e.patternQuery(context.Background(), QueryRequest{Action: "pattern"}, patternArgs{Pattern: "func $F()", Lang: "go"}, map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	got := fmt.Sprintf("%+v", resp["hits"])
	if strings.Contains(got, "canary") || !strings.Contains(got, "func kept()") {
		t.Fatalf("hits = %s, want the main.go hit only", got)
	}
}
