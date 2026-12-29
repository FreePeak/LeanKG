package refresh

import (
	"context"
	"testing"

	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/index/indextest"
)

func TestRunExtractsCodeThroughTheRunner(t *testing.T) {
	t.Setenv("LEANKG_HOME", t.TempDir())
	dir := t.TempDir()
	run, calls := indextest.New(t, index.Result{Files: 7})
	res, err := Run(context.Background(), Options{Project: dir, Path: dir, Index: run})
	if err != nil || res.Code.Files != 7 || *calls != 1 {
		t.Fatalf("%+v, %d runs, %v", res.Code, *calls, err)
	}
}
