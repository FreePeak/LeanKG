package archtest

import (
	"os"
	"strings"
	"testing"
)

// A CGO_CFLAGS in the environment replaces Go's default "-O2 -g", which leaves
// the C parser unoptimised and more than doubles the parse time.
func TestTreeSitterTargetsOptimiseTheParser(t *testing.T) {
	mk, err := os.ReadFile("../../Makefile")
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for line := range strings.Lines(string(mk)) {
		if strings.HasPrefix(line, "\t") && strings.Contains(line, "-tags tstree") {
			seen++
			if !strings.Contains(line, "$(TSTREE_CGO)") {
				t.Errorf("recipe without the parser flags: %q", strings.TrimSpace(line))
			}
		}
	}
	if seen == 0 || !strings.Contains(string(mk), `TSTREE_CGO = CGO_ENABLED=1 CGO_CFLAGS="-O2 -g $$CGO_CFLAGS"`) {
		t.Fatalf("recipes = %d; want them built with -O2 before the environment's flags", seen)
	}
}
