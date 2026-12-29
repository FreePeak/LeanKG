package core

import (
	"context"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/FreePeak/LeanKG/internal/graph"
	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/pathguard"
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
// word, comment lines left out. unread is the files that could not be read.
func namedLines(root string, files []string, name string) (out []namedLine, unread map[string]error) {
	q := regexp.QuoteMeta(name)
	word := regexp.MustCompile(`\b` + q + `\b`)
	decl := regexp.MustCompile(`^(?:export\s+)?(?:async\s+)?(?:func|def|function|fn|class|type)\s+(?:\([^)]*\)\s*)?` + q + `\b`)
	unread = map[string]error{}
	for _, rel := range files {
		src, err := pathguard.ReadFile(root, rel, index.MaxFileBytes(rel))
		if refused(err) {
			unread[rel] = err
		}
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
	return out, unread
}

// pending is what the changed files hold of one name.
type pending struct {
	changed []string
	lines   []namedLine
	unread  map[string]error
}

// lost is the changed files that could not be read.
func (p pending) lost() *notRead {
	n := &notRead{}
	for file, err := range p.unread {
		n.add(file, err)
	}
	return n
}

func (p pending) notRead() string { return p.lost().note() }

func (e *Engine) pendingFor(ctx context.Context, changed []string, symbol string) pending {
	_, root, ok := store.GitSource(ctx, e.st)
	if !ok || len(changed) == 0 {
		return pending{}
	}
	lines, unread := namedLines(root, changed, bareName(symbol))
	return pending{changed: changed, lines: lines, unread: unread}
}

// bareName is the word a call of symbol writes: "path::Type.Method" -> "Method".
func bareName(symbol string) string {
	if _, after, ok := strings.Cut(symbol, "::"); ok {
		symbol = after
	}
	return symbol[strings.LastIndex(symbol, ".")+1:]
}

func (p pending) edited(file string) bool {
	_, changed := slices.BinarySearch(p.changed, file)
	return changed
}

// now is where the use of the name at file:line stands in the working folder,
// old being the source the index holds there. An edit above moves a line
// without changing it, so the nearest line reading old is that use; else the
// line itself must still hold the name. Line 0 asks only whether the file
// still holds it. ok is false when the use is gone.
func (p pending) now(file string, line int, old string) (at int, text string, ok bool) {
	// Of a file that could not be read, no use is said to be gone.
	if !p.edited(file) || p.unread[file] != nil {
		return line, old, true
	}
	for _, l := range p.lines {
		if l.File == file && old != "" && cutSource(l.Text) == old && (at == 0 || abs(l.Line-line) < abs(at-line)) {
			at = l.Line
		}
	}
	if at != 0 {
		return at, old, true
	}
	for _, l := range p.lines {
		if l.File == file && (line == 0 || l.Line == line) {
			return line, cutSource(l.Text), true
		}
	}
	return line, "", false
}

func abs(n int) int { return max(n, -n) }

// stale reports whether file changed and no longer holds the name at all.
func (p pending) stale(file string) bool {
	_, _, ok := p.now(file, 0, "")
	return !ok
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
	p.lost().into(resp)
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
func (e *Engine) callLines(ctx context.Context, p pending, qn string, have map[string]bool) error {
	_, bySeed, _, err := e.walkSites(ctx, []string{qn}, true, "")
	if err != nil {
		return err
	}
	if _, err := movedSites(ctx, e.graphReads(), p, bySeed, map[string]string{}); err != nil {
		return err
	}
	for _, sites := range bySeed {
		for _, s := range sites {
			have[s.File+":"+strconv.Itoa(s.Line)] = true
		}
	}
	return nil
}

// movedSites brings the call sites of bySeed up to the changed files, noting in
// moved what each moved one reads, and returns how many are gone.
func movedSites(ctx context.Context, reads qnReads, p pending, bySeed map[string][]graph.Site, moved map[string]string) (stale int, err error) {
	for seed, list := range bySeed {
		var kept []graph.Site
		for _, s := range list {
			if p.edited(s.File) {
				old, err := reads.lineAt(ctx, s.File, s.Line)
				if err != nil {
					return 0, err
				}
				at, text, ok := p.now(s.File, s.Line, old)
				if !ok {
					stale++
					continue
				}
				if s.Line = at; at > 0 {
					moved[s.File+":"+strconv.Itoa(at)] = text
				}
			}
			kept = append(kept, s)
		}
		bySeed[seed] = kept
	}
	return stale, nil
}

// followEdits also marks each attributed use at the line it has moved to, so
// that a shifted call is not read as an unresolved one.
func (e *Engine) followEdits(ctx context.Context, reads qnReads, attributed map[useKey]bool) error {
	changed := e.changedFiles(ctx)
	if len(changed) == 0 {
		return nil
	}
	byName := map[string]pending{}
	var moved []useKey
	for k := range attributed {
		if _, edited := slices.BinarySearch(changed, k.file); !edited {
			continue
		}
		p, seen := byName[k.name]
		if !seen {
			p = e.pendingFor(ctx, changed, k.name)
			byName[k.name] = p
		}
		old, err := reads.lineAt(ctx, k.file, k.line)
		if err != nil {
			return err
		}
		if at, _, ok := p.now(k.file, k.line, old); ok && at != k.line {
			moved = append(moved, useKey{k.file, at, k.name})
		}
	}
	for _, k := range moved {
		attributed[k] = true
	}
	return nil
}
