package core

import (
	"context"
	"testing"

	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/index/indextest"
)

// An engine with a runner extracts nothing itself and leaves it the lock.
func TestAnEngineExtractsThroughItsRunner(t *testing.T) {
	ctx := context.Background()
	dir := gitRepoWithFile(t)
	e := indexedEngine(t, t.TempDir()) // an empty index
	run, calls := indextest.New(t, index.Result{Files: 7})
	e.projectDir, e.runner = dir, run

	out, err := e.Import(ctx, ImportRequest{Action: "repo", Path: "."})
	if err != nil {
		t.Fatal(err)
	}
	if got := out["indexed"].(map[string]any)["files"]; got != 7 {
		t.Errorf("files %v", got)
	}
	if res, err := e.IndexDir(ctx, dir, nil); err != nil || res.Files != 7 {
		t.Errorf("IndexDir %+v, %v", res, err)
	}
	if n, err := e.st.ElementCount(ctx); err != nil || n != 0 || *calls != 2 {
		t.Errorf("%d elements extracted here, %d runs, %v", n, *calls, err)
	}
}
