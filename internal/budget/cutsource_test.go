package budget

import (
	"strings"
	"testing"
)

// A site whose source line the cap takes whole keeps no separator for it.
func TestCutLeavesNoLoneMarkForASourceLine(t *testing.T) {
	const site = "main.go:3 main.go::run 0.9 | probe() // one"
	for n := 1; n < 60; n++ {
		if got := cutString(site, n); strings.HasSuffix(got, "|…") || strings.HasSuffix(got, "| …") {
			t.Errorf("budget %d: %q", n, got)
		}
	}
}
