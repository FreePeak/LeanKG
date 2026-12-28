package watch

import (
	"context"
	"testing"

	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/index/indextest"
)

func TestAFlushExtractsThroughTheRunner(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	st := openStore(t)
	run, calls := indextest.New(t, index.Result{})
	if err := flushIndex(ctx, st, dir, Options{Index: run}); err != nil || *calls != 1 {
		t.Fatalf("%d runs, %v", *calls, err)
	}
}
