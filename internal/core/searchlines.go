package core

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"math/bits"
	"slices"
	"strings"

	"github.com/FreePeak/LeanKG/internal/store"
)

// extraRows is how many leading rows of a search may get lines of their own.
const extraRows = 3

// rowExtras is what follows each of the first rows of a search, so that the
// reader need not open the file for it: the body line holding query words the
// row lacks, and after the first what it calls. rows are the rows of els.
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
	if hits[0]["file_changed"] == true {
		return out, nil
	}
	calls, err := e.callsLine(ctx, whole[0])
	out[0] += calls
	return out, err
}

// callsNamed is how many callees a calls line names.
const callsNamed = 8

// callsPrefix starts a calls line: names, not paths.
const callsPrefix = "  calls: "

// callsLine names what a function or method calls in the repository, in source
// order, from the rows of the callees answer that are certain. It is no promise
// of every call.
func (e *Engine) callsLine(ctx context.Context, el store.Element) (string, error) {
	if el.ElementType != "function" && el.ElementType != "method" {
		return "", nil
	}
	rows, _, _, err := e.siteRows(ctx, e.graphReads(), el, el.QualifiedName, false, "")
	if err != nil {
		return "", err
	}
	// A row with no line names nothing indexed; a doubtful one is not said.
	rows = slices.DeleteFunc(rows, func(r Relation) bool { return r.Doubt != "" || r.Rel != "calls" || len(r.Lines) == 0 })
	at := func(r Relation) int {
		if len(r.At) == 0 {
			return math.MaxInt
		}
		return r.At[0]
	}
	slices.SortStableFunc(rows, func(a, b Relation) int { return cmp.Compare(at(a), at(b)) })
	var names []string
	for _, r := range rows {
		if _, name, _ := strings.Cut(r.Symbol, "::"); name != "" && !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return "", nil
	}
	line := callsPrefix + strings.Join(names[:min(len(names), callsNamed)], ", ")
	if more := len(names) - callsNamed; more > 0 {
		line += fmt.Sprintf(" +%d more", more)
	}
	return OneLine(line) + "\n", nil
}

// bodyLine is the line below el's first one that holds the most query words
// among those holding one that shown lacks, the first of equals; "" if none.
func bodyLine(el store.Element, shown uint64, held func(string) uint64) string {
	if el.Content == "" || store.SourceMissing(el.Content) {
		return ""
	}
	lines, first := storedLines(el)
	// A number that is not certain is not printed. The numbers hold when the
	// line the element starts at declares it and no line was left out.
	if at := el.LineStart - first; at < 0 || at >= len(lines) || !declares(lines[at], el.Name) {
		return ""
	}
	if len(el.Content) >= clippedContent {
		if el.ElementType == "doc" { // a section leaves other sections' lines out
			return ""
		}
		// The bound may have cut the last line.
		lines = lines[:min(len(lines), strings.Count(el.Content, "\n"))]
	} else if len(lines) <= el.LineEnd-el.LineStart {
		return ""
	}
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

// declares reports whether line can be where the element named name starts: it
// holds the name, or is an annotation over it.
func declares(line, name string) bool {
	line = strings.TrimSpace(line)
	return name != "" && strings.Contains(line, name) ||
		strings.HasPrefix(line, "@") || strings.HasPrefix(line, "#[") || strings.HasPrefix(line, "[")
}

// underRow reports whether line is one a search adds under a row.
func underRow(line string) bool {
	return strings.HasPrefix(line, "  :") || strings.HasPrefix(line, callsPrefix)
}

// rowBytes is what the search answer text takes without the lines under its
// rows.
func rowBytes(text string) int {
	n := 0
	for line := range strings.SplitAfterSeq(text, "\n") {
		if !underRow(line) {
			n += len(line)
		}
	}
	return n
}

// keepUnder leaves out the lines under the rows of a search answer that do not
// fit in *room, and takes those it keeps from it.
func keepUnder(text string, room *int) string {
	var b strings.Builder
	for line := range strings.SplitAfterSeq(text, "\n") {
		if underRow(line) {
			if len(line) > *room {
				continue
			}
			*room -= len(line)
		}
		b.WriteString(line)
	}
	return b.String()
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
