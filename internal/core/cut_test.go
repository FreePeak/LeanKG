package core

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/gitobj/gittest"
)

// A call an edge cap dropped is not in a caller list, so the answer names the
// file that was cut.
func TestCallersNameTheFilesCutAtAnEdgeCap(t *testing.T) {
	dir := t.TempDir()
	var many, busy strings.Builder
	busy.WriteString("def busy():\n")
	for i := range 45 {
		fmt.Fprintf(&many, "def target%d():\n    pass\n\n", i)
		fmt.Fprintf(&busy, "    target%d()\n", i)
	}
	gittest.WriteFile(t, dir, "many.py", many.String())
	gittest.WriteFile(t, dir, "busy.py", busy.String())
	e := indexedEngine(t, dir)
	res, err := e.Relations(context.Background(), "callers", "many.py::target44", 0, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Unverified || !strings.Contains(res.Note, "links cut at the edge cap: ") || !strings.Contains(res.Note, "busy.py") {
		t.Fatalf("unverified = %v, note = %q; want busy.py named as cut", res.Unverified, res.Note)
	}
}
