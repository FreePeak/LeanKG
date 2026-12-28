package core

import (
	"strings"

	"github.com/FreePeak/LeanKG/internal/store"
)

// sourceWidth is where the source line of an answer is cut, in bytes.
const sourceWidth = 100

// SourceLine is line n of el's file as el's stored content holds it, so it
// agrees with the indexed line numbers; "" when the content does not reach n.
// Where the source cannot be read, every line says so.
func SourceLine(el store.Element, n int) string {
	if el.Content == "" {
		return ""
	}
	if store.SourceMissing(el.Content) {
		return cutSource(el.Content)
	}
	lines := strings.Split(el.Content, "\n")
	// Content ends at the element's last line and may start above LineStart
	// with its doc comment.
	first := el.LineEnd - len(lines) + 1
	if len(el.Content) >= clippedContent {
		first = el.LineStart - docLines(lines)
	}
	if n < first || n-first >= len(lines) {
		return ""
	}
	return cutSource(lines[n-first])
}

// cutSource trims one source line and cuts it to sourceWidth.
func cutSource(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > sourceWidth {
		s = store.ClipUTF8(s, sourceWidth) + "..."
	}
	return s
}

// clippedContent is the length from which stored content was cut at the
// index's bound (8000 bytes, less a split rune), so it no longer ends at the
// element's last line.
const clippedContent = 8000 - 3

// docLines counts the comment and annotation lines that lead lines.
func docLines(lines []string) int {
	block := false
	for i, l := range lines {
		l = strings.TrimSpace(l)
		switch {
		case block:
			block = !strings.Contains(l, "*/")
		case strings.HasPrefix(l, "/*"):
			block = !strings.Contains(l, "*/")
		case strings.HasPrefix(l, "//"), strings.HasPrefix(l, "#"), strings.HasPrefix(l, "@"):
		default:
			return i
		}
	}
	return 0
}
