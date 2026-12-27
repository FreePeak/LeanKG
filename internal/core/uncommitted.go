package core

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/FreePeak/LeanKG/internal/store"
)

// The graph holds HEAD. What a callers or impact answer needs from the
// uncommitted files is only the lines that hold the asked name: those the
// answer lacks are listed, rows whose line lost the name are dropped, and a
// name no changed file holds leaves the answer as it is, with no notice.

// uncommittedShown caps the lines of changed files an answer lists, and
// uncommittedText the source shown of each.
const (
	uncommittedShown = 5
	uncommittedText  = 60
)

type namedLine struct {
	File string
	Line int
	Text string
	Decl bool // the line declares the name
}

var commentStart = []string{"//", "/*", "* ", "#"}

// namedLines is the lines of files (relative to root) that hold name as a whole
// word, comment lines left out. A file that cannot be read holds none.
func namedLines(root string, files []string, name string) []namedLine {
	q := regexp.QuoteMeta(name)
	word := regexp.MustCompile(`\b` + q + `\b`)
	decl := regexp.MustCompile(`^(?:export\s+)?(?:async\s+)?(?:func|def|function|fn|class|type)\s+(?:\([^)]*\)\s*)?` + q + `\b`)
	var out []namedLine
	for _, rel := range files {
		src, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil || !word.Match(src) {
			continue
		}
		for i, line := range strings.Split(string(src), "\n") {
			text := strings.TrimSpace(line)
			if !word.MatchString(text) || slices.ContainsFunc(commentStart, func(p string) bool { return strings.HasPrefix(text, p) }) {
				continue
			}
			out = append(out, namedLine{File: rel, Line: i + 1, Text: text, Decl: decl.MatchString(text)})
		}
	}
	return out
}

// pending is what the changed files hold of one name.
type pending struct {
	changed []string
	lines   []namedLine
}

func (e *Engine) pendingFor(ctx context.Context, changed []string, symbol string) pending {
	_, root, ok := store.GitSource(ctx, e.st)
	if !ok || len(changed) == 0 {
		return pending{}
	}
	return pending{changed: changed, lines: namedLines(root, changed, bareName(symbol))}
}

// bareName is the word a call of symbol writes: "path::Type.Method" -> "Method".
func bareName(symbol string) string {
	if _, after, ok := strings.Cut(symbol, "::"); ok {
		symbol = after
	}
	return symbol[strings.LastIndex(symbol, ".")+1:]
}

// stale reports whether a use of the name at file:line is gone: the file
// changed and the line, or for line 0 the whole file, no longer holds it.
func (p pending) stale(file string, line int) bool {
	if _, changed := slices.BinarySearch(p.changed, file); !changed {
		return false
	}
	return !slices.ContainsFunc(p.lines, func(l namedLine) bool { return l.File == file && (line == 0 || l.Line == line) })
}

// missing is the lines the answer does not have, production first: those shown
// as "path:line | source", and how many there are.
func (p pending) missing(have map[string]bool, keep func(string) bool) (shown []string, total int) {
	for _, inTests := range []bool{false, true} {
		for _, l := range p.lines {
			at := l.File + ":" + strconv.Itoa(l.Line)
			if l.Decl || isTestPath(l.File) != inTests || !keep(l.File) || have[at] {
				continue
			}
			total++
			if len(shown) < uncommittedShown {
				text := l.Text
				if r := []rune(text); len(r) > uncommittedText {
					text = string(r[:uncommittedText]) + "..."
				}
				shown = append(shown, at+" | "+text)
			}
		}
	}
	return shown, total
}

// declares is the changed file that declares symbol, "" for none: a symbol the
// index does not have yet is answered from there.
func (p pending) declares(symbol string) string {
	path, rest, qualified := strings.Cut(symbol, "::")
	if !qualified {
		rest = symbol
	}
	owner, _, method := strings.Cut(rest, ".")
	for _, l := range p.lines {
		if l.Decl && (!qualified || l.File == path) && (!method || strings.Contains(l.Text, owner)) {
			return l.File
		}
	}
	return ""
}

// uncommittedAnswer adds to a JSON callers or impact answer what the changed
// files hold, and reports whether they hold anything.
func uncommittedAnswer(resp map[string]any, p pending, have map[string]bool, keep func(string) bool, stale int) bool {
	lines, total := p.missing(have, keep)
	if total > 0 {
		resp["uncommitted"], resp["uncommitted_total"] = lines, total
	}
	if stale > 0 {
		resp["stale_dropped"] = stale
	}
	return total > 0 || stale > 0
}

// answeredFromChanges answers a symbol only a changed file declares.
func (e *Engine) answeredFromChanges(ctx context.Context, resp map[string]any, symbol, key string) bool {
	p := e.pendingFor(ctx, e.changedFiles(ctx), symbol)
	file := p.declares(symbol)
	if file == "" {
		return false
	}
	resp["hits"], resp[key], resp["resolved"] = []any{}, []any{}, true
	resp["declared_in_uncommitted"] = file
	uncommittedAnswer(resp, p, nil, func(string) bool { return true }, 0)
	return true
}

// callLines marks the call lines of qn the index holds: an impact answer names
// those callers, so their lines are not news.
func (e *Engine) callLines(ctx context.Context, qn string, have map[string]bool) error {
	_, bySeed, _, err := e.walkSites(ctx, []string{qn}, true, "")
	if err != nil {
		return err
	}
	for _, sites := range bySeed {
		for _, s := range sites {
			have[s.File+":"+strconv.Itoa(s.Line)] = true
		}
	}
	return nil
}
