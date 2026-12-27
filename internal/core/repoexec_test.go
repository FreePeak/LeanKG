package core

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/setupcfg"
)

// A server that indexes content other people push starts no external tool on
// it at query time either: by marker setting, or by serving several projects.
func TestQueriesStartNoToolWhenRepoExecIsForbidden(t *testing.T) {
	for name, why := range map[string]string{"marker": setupcfg.WebhookSecretEnv, "shared": "several projects"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			e, _ := newEngine(t)
			e.projectDir = dir
			if name == "marker" {
				t.Setenv(setupcfg.WebhookSecretEnv, "test-only")
			} else {
				t.Setenv(setupcfg.WebhookSecretEnv, "")
				setupcfg.MarkShared(dir)
			}
			ctx := context.Background()
			_, err := e.lspQuery(ctx, QueryRequest{Action: "lsp"}, lspArgs{Lang: "go"}, map[string]any{})
			if err == nil || !strings.Contains(err.Error(), why) {
				t.Errorf("lsp: %v, want the repository-exec refusal", err)
			}
			resp, err := e.patternQuery(ctx, QueryRequest{Action: "pattern"}, patternArgs{Pattern: "func $F()", Lang: "go"}, map[string]any{})
			if err != nil {
				t.Fatal(err)
			}
			if got := fmt.Sprint(resp["retrieval"]); !strings.Contains(got, "L2") || !strings.Contains(got, why) {
				t.Errorf("pattern: %s, want keyword search with the reason", got)
			}
		})
	}
}
