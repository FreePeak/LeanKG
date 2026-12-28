package index

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/gitobj/gittest"
	"github.com/FreePeak/LeanKG/internal/store"
)

// A blobless clone holds no blob: indexing fetches none, and does not claim to
// mirror the commit until the files are there.
func TestIndexAPartialClone(t *testing.T) {
	ctx := context.Background()
	origin := gitIndexFixture(t)
	gittest.WriteFile(t, origin, "big.js", "// "+strings.Repeat("x", maxIndexFileBytes)+"\n")
	gittest.Git(t, origin, "add", "big.js")
	gittest.Git(t, origin, "commit", "-qm", "big")
	clone := gittest.PartialClone(t, origin)
	mark := filepath.Join(t.TempDir(), "fetched")
	gittest.Git(t, clone, "config", "remote.origin.uploadpack", "touch '"+mark+"'; git-upload-pack")
	st := gitIndexStore(t)
	for range 2 {
		res := gitIndexRun(t, st, clone)
		if res.Files != 0 || res.Failed != 3 || res.DeletedFiles != 0 ||
			res.NotPresentNote() != "3 files are not present in this partial clone" {
			t.Fatalf("result %+v", res)
		}
		if incomplete, err := store.IndexIncomplete(ctx, st); err != nil || !incomplete {
			t.Fatalf("IndexIncomplete = %v, %v; want true", incomplete, err)
		}
		if head, _, err := store.Head(ctx, st); err != nil || head != "" {
			t.Fatalf("Head = %q, %v; want none", head, err)
		}
	}
	if _, err := os.Stat(mark); err == nil {
		t.Fatal("indexing fetched from the remote")
	}

	gittest.Git(t, clone, "checkout", "-q", "main") // the owner fetches the files
	res := gitIndexRun(t, st, clone)
	if !gitIndexHas(t, st, "a.go::Committed") || res.SkippedLarge != 1 || res.Failed != 0 {
		t.Fatalf("result %+v", res)
	}
	if incomplete, err := store.IndexIncomplete(ctx, st); err != nil || incomplete {
		t.Fatalf("IndexIncomplete = %v, %v; want false", incomplete, err)
	}
}
