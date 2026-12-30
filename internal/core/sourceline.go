package core

import (
	"context"
	"slices"
	"strings"

	"github.com/FreePeak/LeanKG/internal/index"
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
// Only the lines that stand where the file has them are returned.
func storedLines(el store.Element) ([]string, int) {
	lines := strings.Split(el.Content, "\n")
	clipped := len(el.Content) >= clippedContent
	// A hit's snippet (shapeElement) is cut too, and says so.
	cut := clipped || len(el.Content) >= hitSnippetBytes && strings.HasSuffix(el.Content, "…")
	first, said := textLine(el)
	if !said && clipped {
		// A store that does not say: count the comment above the declaration.
		// Nothing is above line 1 to be one.
		first = el.LineStart - min(docLines(lines), max(el.LineStart-1, 0))
	}
	// A snippet cut where a line begins holds nothing of that line.
	if last := len(lines) - 1; cut && last > 0 && slices.Contains([]string{"…", "/…"}, strings.TrimSpace(lines[last])) {
		lines = lines[:last]
	}
	// The cut may have halved the last line, and a short half line would pass
	// for a whole one; a long one is printed as cut, and a snippet's says it is.
	if last := len(lines) - 1; cut && last > 0 && len(strings.TrimSpace(lines[last])) <= sourceWidth &&
		!strings.HasSuffix(lines[last], "…") {
		lines = lines[:last]
	}
	switch {
	case el.Language == "md":
		// A section's text starts at its title and skips the bodies under it.
		if len(lines) <= el.LineEnd-el.LineStart {
			lines = index.MarkdownOwnLines(lines)
		}
		return lines, el.LineStart
	case said || clipped:
		return lines, first
	}
	// Content ends at the element's last line and may start above LineStart
	// with its doc comment.
	return lines, el.LineEnd - len(lines) + 1
}

// textLine is the file line of the first line of el's content, where the
// metadata says it: a number read back from a store is a float64.
func textLine(el store.Element) (int, bool) {
	switch n := el.Metadata[index.TextLineKey].(type) {
	case int:
		return n, true
	case float64:
		return int(n), true
	}
	return 0, false
}

// holdsLine reports that el's stored text has line n of its file.
func holdsLine(el store.Element, n int) bool {
	if el.Content == "" || n < el.LineStart || n > el.LineEnd {
		return false
	}
	if store.SourceMissing(el.Content) {
		return true
	}
	lines, first := storedLines(el)
	return n >= first && n-first < len(lines)
}

// holder is the smallest element of file whose stored text has line. added says
// that a smaller one covers the line without holding it, or that the text stops
// at the declaration.
func (r qnReads) holder(ctx context.Context, file string, line int) (best store.Element, added bool, err error) {
	els, err := r.withText(ctx, file)
	if err != nil {
		return best, false, err
	}
	var near store.Element
	smaller := func(el, than store.Element) bool {
		return than.Content == "" || el.LineEnd-el.LineStart < than.LineEnd-than.LineStart
	}
	for _, el := range els {
		if el.Content == "" || line < el.LineStart || line > el.LineEnd {
			continue
		}
		if smaller(el, near) {
			near = el
		}
		if smaller(el, best) && holdsLine(el, line) {
			best = el
		}
	}
	_, short := textLine(best)
	short = short && len(best.Content) < clippedContent
	return best, best.Content != "" && (short || smaller(near, best)), nil
}

// wholeLine is lineAt uncut.
func (r qnReads) wholeLine(ctx context.Context, file string, line int) (string, error) {
	best, _, err := r.holder(ctx, file, line)
	return storedLine(best, line), err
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
