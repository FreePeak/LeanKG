package store

import (
	"strings"
	"testing"
	"unsafe"
)

// TestClipUTF8KeepsNoLargerString: a cut text is a copy, or the whole string it
// came from stays in memory for as long as the cut does.
func TestClipUTF8KeepsNoLargerString(t *testing.T) {
	long := strings.Repeat("a", 1<<20)
	if got := ClipUTF8(long, 8); got != "aaaaaaaa" || unsafe.StringData(got) == unsafe.StringData(long) {
		t.Fatalf("ClipUTF8 = %q, a slice of its input", got)
	}
}
