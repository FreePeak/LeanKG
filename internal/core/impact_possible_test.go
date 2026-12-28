package core_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/core"
)

// An impact answer names its possible sites by file, one row each, a fixed
// number of files; the limit it says lists the rest.
func TestImpactNamesPossibleSitesByFile(t *testing.T) {
	files := map[string]string{"lib/pot.ts": "export class Pot {\n  pour() {}\n}\n"}
	for i := range 12 {
		files[fmt.Sprintf("far/f%02d.ts", i)] = "export function f(x: any) {\n  x.pour()\n  x.pour()\n}\n"
	}
	e := indexed(t, files)
	ask := func(limit int) string {
		return compactText(t, e, core.QueryRequest{Action: "impact", Query: "lib/pot.ts::Pot.pour", Limit: limit})
	}
	got := ask(0)
	if strings.Count(got, ":2,3 possible\n") != 8 || strings.Contains(got, "x.pour()") {
		t.Fatalf("want 8 rows of one file each:\n%s", got)
	}
	for _, want := range []string{"possible=24", "(8 more possible sites not listed; limit=25 lists all)"} {
		if !strings.Contains(got, want) {
			t.Errorf("want %q in:\n%s", want, got)
		}
	}
	if all := ask(25); strings.Count(all, ":2,3 possible\n") != 12 || strings.Contains(all, "not listed") {
		t.Errorf("the limit lists all:\n%s", all)
	}
}
