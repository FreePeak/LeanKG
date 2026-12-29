package dashboard

import (
	"testing"

	"github.com/FreePeak/LeanKG/internal/core"
)

// A project indexed by another LeanKG shows as stale, with the reason.
func TestIndexStateOfAnotherVersion(t *testing.T) {
	got := indexOf(map[string]any{"elements": 1, "freshness": "possibly_stale", "index_outdated": core.OutdatedReason}, false)
	if got.State != "stale" || got.Reason != core.OutdatedReason {
		t.Fatalf("state %q, reason %q", got.State, got.Reason)
	}
}
