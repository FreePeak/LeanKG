package core

import (
	"context"
	"testing"

	"github.com/FreePeak/LeanKG/internal/gitobj/gittest"
)

func TestImportOfAPartialCloneSaysWhyFilesFailed(t *testing.T) {
	gittest.SkipWithoutGit(t)
	origin := t.TempDir()
	gittest.Git(t, origin, "init", "-q")
	gittest.WriteFile(t, origin, "a.go", "package a\n")
	gittest.Git(t, origin, "add", "-A")
	gittest.Git(t, origin, "commit", "-qm", "one")
	e, _ := newEngine(t)
	out, err := e.Import(context.Background(), ImportRequest{Action: "repo", Path: gittest.PartialClone(t, origin)})
	if err != nil {
		t.Fatal(err)
	}
	indexed, _ := out["indexed"].(map[string]any)
	if got := indexed["failed_reason"]; got != "1 file is not present in this partial clone" {
		t.Fatalf("indexed = %v", indexed)
	}
}
