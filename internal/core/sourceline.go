package core

import (
	"context"
	"strings"

	"github.com/FreePeak/LeanKG/internal/store"
)

// sourceWidth is where the source line of an answer is cut, in bytes.
const sourceWidth = 100

// SourceLine is line n of el's file as el's stored content holds it, so it
// agrees with the indexed line numbers; "" when the content does not reach n.
// Where the source cannot be read, every line says so.
func SourceLine(el store.Element, n int) string {
	if store.SourceMissing(el.Content) {
		return cutSource(el.Content)
	}
	return cutSource(storedLine(el, n))
}

// storedLine is line n of el's file as el's content holds it, uncut.
func storedLine(el store.Element, n int) string {
	if el.Content == "" {
		return ""
	}
	lines, first := storedLines(el)
	if n < first || n-first >= len(lines) {
		return ""
	}
	return lines[n-first]
}

// storedLines is the lines of el's content and the file line of the first one.
func storedLines(el store.Element) ([]string, int) {
	lines := strings.Split(el.Content, "\n")
	// Content ends at the element's last line and may start above LineStart
	// with its doc comment.
	if len(el.Content) >= clippedContent {
		// Nothing is above line 1 to be a doc comment: "# Title" and
		// "#include" there are the element's own lines.
		first := el.LineStart - min(docLines(lines), max(el.LineStart-1, 0))
		// The bound may have cut the last line, and a short half line would
		// pass for a whole one; a long one is printed as cut.
		if last := len(lines) - 1; last > 0 && len(strings.TrimSpace(lines[last])) <= sourceWidth {
			lines = lines[:last]
		}
		return lines, first
	}
	return lines, el.LineEnd - len(lines) + 1
}

// wholeLine is lineAt uncut: the smallest element covering the line holds it.
func (r qnReads) wholeLine(ctx context.Context, file string, line int) (string, error) {
	els, err := r.withText(ctx, file)
	if err != nil {
		return "", err
	}
	var best store.Element
	for _, el := range els {
		if el.LineStart <= line && line <= el.LineEnd && el.Content != "" &&
			(best.Content == "" || el.LineEnd-el.LineStart < best.LineEnd-best.LineStart) {
			best = el
		}
	}
	return storedLine(best, line), nil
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
