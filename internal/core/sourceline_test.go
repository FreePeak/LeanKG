package core

import (
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/store"
)

func TestSourceLine(t *testing.T) {
	short := store.Element{LineStart: 3, LineEnd: 5, Content: "// Doc.\nfunc F() {\n\tg()\n}"}
	for n, want := range map[int]string{1: "", 2: "// Doc.", 3: "func F() {", 4: "g()", 6: ""} {
		if got := SourceLine(short, n); got != want {
			t.Errorf("line %d = %q, want %q", n, got, want)
		}
	}
	// Content cut at the bound no longer ends at LineEnd: it starts at the doc.
	long := store.Element{LineStart: 3, LineEnd: 900, Content: "// Doc.\nfunc F() {\n\tg()\n" + strings.Repeat("x", clippedContent)}
	if got := SourceLine(long, 4); got != "g()" {
		t.Errorf("clipped content line 4 = %q, want g()", got)
	}
	if got := SourceLine(long, 5); len(got) != sourceWidth+3 {
		t.Errorf("long line has %d bytes, want it cut", len(got))
	}
}
