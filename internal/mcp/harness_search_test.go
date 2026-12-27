package mcp

import (
	"context"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/auth"
)

// harness_search reads central banks, so it is routed as agent_recall is: the
// project argument names the caller, and a limited caller is refused.
func TestHarnessSearchIsRoutedAsAgentRecall(t *testing.T) {
	t.Setenv("LEANKG_HOME", "")
	srv := agentRecallSetup(t)
	args := `{"action":"memory","query":"audits","project":"` + placeholderRepoDir + `","args":{"command":"harness_search","kinds":["memory"]}}`
	out, err := callAgentQuery(context.Background(), srv, args)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "Release freeze") {
		t.Errorf("answer for an unregistered project lacks its memory: %s", out)
	}
	ctx := auth.WithAuth(context.Background(), auth.AuthContext{Role: auth.Viewer, Via: auth.ViaToken, Scopes: []string{"project:repo-alpha"}})
	if out, err := callAgentQuery(ctx, srv, args); err == nil && !strings.Contains(out, "spans every repository") {
		t.Errorf("limited caller answered: %s", out)
	}
}
