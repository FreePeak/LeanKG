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
	// Nor a mark that would make its line number look cut short.
	if got := cutRunes("a.go:110 | probe()", len("a.go:110 | ")); got != "a.go:110" {
		t.Errorf("a site without its text = %q", got)
	}
}
