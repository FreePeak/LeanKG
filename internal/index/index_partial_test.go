package index

import (
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/gitobj/gittest"
)

// A blobless clone lists no size for a blob it does not hold.
func TestIndexAPartialClone(t *testing.T) {
	origin := gitIndexFixture(t)
	gittest.WriteFile(t, origin, "big.js", "// "+strings.Repeat("x", maxIndexFileBytes)+"\n")
	gittest.Git(t, origin, "add", "big.js")
	gittest.Git(t, origin, "commit", "-qm", "big")
	clone := gittest.PartialClone(t, origin)
	st := gitIndexStore(t)
	res := gitIndexRun(t, st, clone)
	if !gitIndexHas(t, st, "a.go::Committed") || res.SkippedLarge != 1 || res.DeletedFiles != 0 {
		t.Fatalf("result %+v", res)
	}
	if res := gitIndexRun(t, st, clone); res.Files != 0 || res.SkippedLarge != 1 || res.DeletedFiles != 0 {
		t.Fatalf("second run %+v", res)
	}
}
