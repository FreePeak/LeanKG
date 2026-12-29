package index

import (
	"runtime"
	"strings"
	"testing"
	"unsafe"

	"github.com/FreePeak/LeanKG/internal/store"
)

// TestContentCostsNoMoreThanItsLimit: a minified file holds thousands of
// functions on one long line, and each element's text is that line. The bytes
// allocated for the texts follow the limit of a text, not the line, and no text
// keeps the file's copy alive.
func TestContentCostsNoMoreThanItsLimit(t *testing.T) {
	src := "/* banner */\n" + strings.Repeat("x", 1<<20)
	lines := strings.Split(src, "\n")
	els := make([]indexedElem, 4000)
	for i := range els {
		els[i] = indexedElem{etype: "function", lang: "js", start: 2, end: 2}
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	boundContent(els, lines)
	runtime.ReadMemStats(&after)

	if got, limit := after.TotalAlloc-before.TotalAlloc, uint64(3*maxContent*len(els)); got > limit {
		t.Fatalf("allocated %d MB for %d texts, want at most %d MB", got>>20, len(els), limit>>20)
	}
	want := store.ClipUTF8(src, maxContent)
	for _, e := range els {
		if e.content != want || e.docLen != len("/* banner */")+1 {
			t.Fatalf("content of %d bytes, docLen %d", len(e.content), e.docLen)
		}
	}
	one := []indexedElem{{etype: "function", lang: "js", start: 1, end: 1}}
	boundContent(one, lines)
	if unsafe.StringData(one[0].content) == unsafe.StringData(lines[0]) {
		t.Fatal("content is a slice of the file")
	}
}
