package core

import (
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/store"
	"github.com/FreePeak/LeanKG/internal/telemetry"
)

// "complete for known forms" promises nothing of other forms, so it marks no
// claim; a site it names as unresolved leaves the answer partial.
func TestMarkOfAListThatIsCompleteForKnownForms(t *testing.T) {
	for want, resp := range map[string]map[string]any{
		"":                    {"freshness": store.FreshnessFresh, "timers_not_judged": 1},
		telemetry.MarkPartial: {"freshness": store.FreshnessFresh, "unresolved": 2},
	} {
		var mark string
		line := entryState(resp, CompactStyle{mark: &mark}, nil)
		if !strings.Contains(line, "complete for known forms") || mark != want {
			t.Errorf("mark %q, want %q: %s", mark, want, line)
		}
	}
}
