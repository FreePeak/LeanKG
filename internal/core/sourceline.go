package core

import (
	"context"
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
	bounded := len(el.Content) >= clippedContent
	var first int
	switch {
	case el.Language == "md":
		// A section's text starts at its title and skips the bodies under it;
		// the document's own, at line 1, is the file.
		first = el.LineStart
		if len(lines) <= el.LineEnd-el.LineStart && !(bounded && el.LineStart == 1) {
			lines = index.MarkdownOwnLines(lines)
		}
	case el.Metadata[index.DeclarationKey] == true:
		return lines, el.LineStart - len(lines) + 1
	case bounded:
		// Nothing is above line 1 to be a doc comment: "# Title" and
		// "#include" there are the element's own lines.
		first = el.LineStart - min(docLines(lines), max(el.LineStart-1, 0))
	default:
		// Content ends at the element's last line and may start above
		// LineStart with its doc comment.
		return lines, el.LineEnd - len(lines) + 1
	}
	// The bound may have cut the last line, and a short half line would pass
	// for a whole one; a long one is printed as cut.
	if last := len(lines) - 1; bounded && last > 0 && len(strings.TrimSpace(lines[last])) <= sourceWidth {
		lines = lines[:last]
	}
	return lines, first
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

// holder is the smallest element of file whose stored text has line.
func (r qnReads) holder(ctx context.Context, file string, line int) (store.Element, error) {
	var best store.Element
	els, err := r.withText(ctx, file)
	if err != nil {
		return best, err
	}
	for _, el := range els {
		if (best.Content == "" || el.LineEnd-el.LineStart < best.LineEnd-best.LineStart) && holdsLine(el, line) {
			best = el
		}
	}
	return best, nil
}

// wholeLine is lineAt uncut.
func (r qnReads) wholeLine(ctx context.Context, file string, line int) (string, error) {
	best, err := r.holder(ctx, file, line)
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
