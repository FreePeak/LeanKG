package core

import (
	"context"
	"fmt"
	"math/bits"
	"strings"

	"github.com/FreePeak/LeanKG/internal/store"
)

// extraRows is how many leading rows of a search may get lines of their own.
const extraRows = 3

// rowExtras is what follows each of the first rows of a search, so that the
// reader need not open the file for it: the body line holding query words the
// row lacks. rows are the rows of els.
func (e *Engine) rowExtras(ctx context.Context, req QueryRequest, resp map[string]any, hits []map[string]any, els []store.Element, rows []string) ([]string, error) {
	out := make([]string, min(len(els), extraRows))
	// The lines of an index behind the tree may have moved.
	if index := answerIndex(resp); len(out) == 0 || index == indexBehind || index == indexOutdated {
		return out, nil
	}
	whole := els[:len(out)]
	if req.Style.SnippetOnly { // a hit's snippet is not the whole body
		var err error
		if whole, err = e.HitElements(ctx, hits[:len(out)], true); err != nil {
			return nil, err
		}
	}
	held := store.HeldWords(req.Query)
	for i, el := range whole {
		if hits[i]["file_changed"] != true {
			out[i] = bodyLine(el, held(rows[i]), held)
		}
	}
	return out, nil
}

// bodyLine is the line below el's first one that holds the most query words
// among those holding one that shown lacks, the first of equals; "" if none.
func bodyLine(el store.Element, shown uint64, held func(string) uint64) string {
	if el.Content == "" || store.SourceMissing(el.Content) {
		return ""
	}
	lines, first := storedLines(el)
	best, out := 0, ""
	for i := max(el.LineStart+1-first, 0); i < len(lines) && first+i <= el.LineEnd; i++ {
		// Only what is printed counts: a long line is cut.
		src := cutSource(lines[i])
		if words := held(src); words&^shown != 0 && bits.OnesCount64(words) > best {
			best, out = bits.OnesCount64(words), OneLine(fmt.Sprintf("  :%d | %s", first+i, src))+"\n"
		}
	}
	return out
}

// withExtras joins rows, each followed by its extra lines while they fit in
// what the rows leave of maxBytes: an extra line never costs a row.
func withExtras(rows, extras []string, reserved, maxBytes int) string {
	room := maxBytes - reserved
	for _, r := range rows {
		room -= len(r)
	}
	var b strings.Builder
	for i, r := range rows {
		b.WriteString(r)
		if i < len(extras) && (maxBytes <= 0 || len(extras[i]) <= room) {
			b.WriteString(extras[i])
			room -= len(extras[i])
		}
	}
	return b.String()
}
