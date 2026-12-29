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
// row lacks, and after the first what it calls. rows are the rows of els. The
// index may be behind the file, or number a clipped element wrong, so both are
// said only of an element whose stored lines the file holds where they were.
func (e *Engine) rowExtras(ctx context.Context, req QueryRequest, hits []map[string]any, els []store.Element, rows []string) ([]string, error) {
	out := make([]string, min(len(els), extraRows))
	if len(out) == 0 {
		return out, nil
	}
	whole := els[:len(out)]
	if req.Style.SnippetOnly { // a hit's snippet is not the whole body
		var err error
		if whole, err = e.HitElements(ctx, hits[:len(out)], true); err != nil {
			return nil, err
		}
	}
	held, files := store.HeldWords(req.Query), map[string][]string{}
	last := 0 // the last line of the first element that stands
	for i, el := range whole {
		lines, first := e.standing(el, files)
		out[i] = bodyLine(el, lines, first, held(rows[i]), held)
		if i == 0 && len(lines) > 0 {
			last = first + len(lines) - 1
		}
	}
	calls, err := e.callsLine(ctx, whole[0], last)
	out[0] += calls
	return out, err
}

// standing is the stored lines of el and the file line of the first, when the
// file on disk holds all of them there now; else none. files is what has been
// read.
func (e *Engine) standing(el store.Element, files map[string][]string) ([]string, int) {
	disk, ok := files[el.FilePath]
	if !ok {
		// A file that cannot be read holds nothing.
		if src, err := e.readFile(el.FilePath); err == nil {
			disk = strings.Split(string(src), "\n")
		}
		files[el.FilePath] = disk
	}
	lines, first := storedLines(el)
	if len(el.Content) >= clippedContent { // the bound may have cut the last one
		lines = lines[:min(len(lines), strings.Count(el.Content, "\n"))]
	}
	end := first - 1 + len(lines)
	if first < 1 || end > len(disk) || !slices.EqualFunc(disk[first-1:end], lines, func(a, b string) bool {
		return strings.TrimSuffix(a, "\r") == strings.TrimSuffix(b, "\r")
	}) {
		return nil, 0
	}
	return lines, first
}

// callsNamed is how many callees a calls line names.
const callsNamed = 8

// callsPrefix starts a calls line: names, not paths.
const callsPrefix = "  calls: "

// callsLine names what a function or method calls in the repository, in source
// order, from the rows of the callees answer that are certain and are called on
// a line up to last. It is no promise of every call.
func (e *Engine) callsLine(ctx context.Context, el store.Element, last int) (string, error) {
	if last == 0 || el.ElementType != "function" && el.ElementType != "method" {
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
		_, name, _ := strings.Cut(r.Symbol, "::")
		here := slices.ContainsFunc(r.At, func(n int) bool { return n <= last })
		if name != "" && here && !slices.Contains(names, name) {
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
// lines are el's from line first on. An import has no body: its range runs on
// to the next definition the extractor knows.
func bodyLine(el store.Element, lines []string, first int, shown uint64, held func(string) uint64) string {
	if el.ElementType == "import" {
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
