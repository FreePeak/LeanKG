package core

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/setupcfg"
)

// A server that indexes content other people push starts no external tool on
// it at query time either.
func TestQueriesStartNoToolWhenRepoExecIsForbidden(t *testing.T) {
	t.Setenv(setupcfg.WebhookSecretEnv, "test-only")
	e, _ := newEngine(t)
	ctx := context.Background()
	_, err := e.lspQuery(ctx, QueryRequest{Action: "lsp"}, lspArgs{Lang: "go"}, map[string]any{})
	if err == nil || !strings.Contains(err.Error(), setupcfg.WebhookSecretEnv) {
		t.Errorf("lsp: %v, want the repository-exec refusal", err)
	}
	resp, err := e.patternQuery(ctx, QueryRequest{Action: "pattern"}, patternArgs{Pattern: "func $F()", Lang: "go"}, map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(resp["retrieval"]); !strings.Contains(got, "L2") || !strings.Contains(got, setupcfg.WebhookSecretEnv) {
		t.Errorf("pattern: %s, want keyword search with the reason", got)
	}
}
