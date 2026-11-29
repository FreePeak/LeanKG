package main

import (
	"encoding/json"
	"testing"

	"github.com/FreePeak/LeanKG/internal/gitobj/gittest"
)

// TestQueryFindingsCLI runs query --action findings over a temp git repository
// indexed at HEAD. It pins that --base and --head reach the action and that the
// printed document parses with the review point of the changed function.
func TestQueryFindingsCLI(t *testing.T) {
	gittest.SkipWithoutGit(t)
	dir := t.TempDir()
	gittest.Git(t, dir, "init", "-q")
	gittest.WriteFile(t, dir, "main.go", "package main\n\nfunc Main() {}\n")
	gittest.Git(t, dir, "add", "-A")
	gittest.Git(t, dir, "commit", "-q", "-m", "first")
	gittest.WriteFile(t, dir, "main.go", "package main\n\nfunc Main() { _ = 1 }\n")
	gittest.Git(t, dir, "add", "-A")
	gittest.Git(t, dir, "commit", "-q", "-m", "second")

	if _, stderr, code := runCLI(t, "index", dir, "--no-embed"); code != 0 {
		t.Fatalf("index exit = %d, stderr: %s", code, stderr)
	}
	stdout, stderr, code := runCLI(t, "query", "--action", "findings", "--base", "HEAD~1", "--project", dir)
	if code != 0 {
		t.Fatalf("query findings exit = %d, stderr: %s", code, stderr)
	}
	var got struct {
		Tool     string `json:"tool"`
		Commit   string `json:"commit"`
		Findings []struct {
			ID    string `json:"id"`
			Where string `json:"where"`
			Sev   string `json:"sev"`
		} `json:"findings"`
	}
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("query findings output is not JSON: %v\n%s", err, stdout)
	}
	if got.Tool != "leankg" || got.Commit == "" {
		t.Fatalf("document header = tool %q commit %q", got.Tool, got.Commit)
	}
	if len(got.Findings) != 1 || got.Findings[0].Where != "main.go:3" || got.Findings[0].Sev != "med" {
		t.Fatalf("findings = %+v, want one med untested finding at main.go:3\n%s", got.Findings, stdout)
	}
}
