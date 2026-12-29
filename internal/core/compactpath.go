package core

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/FreePeak/LeanKG/internal/graph"
	"github.com/FreePeak/LeanKG/internal/store"
)

// pathAnswer is a compact path answer as it is built.
type pathAnswer struct {
	rows, sources []string // one edge each
	files         []string
	uncertain     int
}

func (p pathAnswer) write(b *answerText, sources bool) {
	for i, row := range p.rows {
		if sources && p.sources[i] != "" {
			row += " | " + p.sources[i]
		}
		b.line("%s", row)
	}
}

// compactPath answers path: one line per edge of a shortest path, where it is
// made, its two ends and the source line, then the state line. A name of
// several symbols is searched from, or to, all of them.
func (e *Engine) compactPath(ctx context.Context, req QueryRequest) (string, map[string]any, error) {
	a, err := decodeArgs[graphArgs](req.Args)
	if err != nil {
		return "", nil, err
	}
	if err := needSymbol(req.Action, req.Query); err != nil {
		return "", nil, err
	}
	if a.To == "" {
		return "", nil, errPathNeedsTo
	}
	if err := e.rebuilding(ctx); err != nil {
		return "", nil, err
	}
	raw := map[string]any{"freshness": store.FreshnessFresh, "reachable": false,
		"retrieval": map[string]any{"rung": "graph", "reason": "path from " + req.Query}}
	defer e.stampAccess(ctx, raw, false)
	reads := e.graphReads()
	var ends [2][]string
	var named [2]string
	var several, spelling []string
	for i, name := range []string{req.Query, a.To} {
		seeds, err := e.relationSeeds(ctx, name)
		// An unknown end has no seeds, and is answered below as one.
		var unknown *UnknownSymbolError
		if err != nil && !errors.As(err, &unknown) {
			return "", nil, err
		}
		for _, qn := range seeds {
			if ok, err := graph.Known(ctx, reads, qn); err != nil {
				return "", nil, err
			} else if ok {
				ends[i] = append(ends[i], qn)
			}
		}
		if otherSpelling(name, ends[i]) {
			spelling = append(spelling, spellingNote(name, strings.Join(ends[i][:min(len(ends[i]), answeredCandidates)], ", ")))
		}
		switch len(ends[i]) {
		case 0:
			names, err := e.didYouMean(ctx, name)
			if err != nil {
				return "", nil, err
			}
			raw["hits"] = []any{}
			stampUnchecked(raw, e.worktreeState(ctx).unchecked)
			text, err := e.MissName(ctx, name, &UnknownSymbolError{Suggestions: names}, nil, req.Style)
			return text, raw, err
		case 1:
			named[i] = ends[i][0]
		default:
			named[i] = name
			several = append(several, fmt.Sprintf("%s is %d symbols", name, len(ends[i])))
		}
	}
	depth := 0
	if a.Depth != nil {
		depth = *a.Depth
	}
	route, err := graph.FindPath(ctx, e.st, ends[0], ends[1], depth)
	if err != nil {
		return "", nil, err
	}
	var forward, back pathAnswer
	var b answerText
	var words, reversed []string
	var note, reverseNote, result string
	if route.Path != nil {
		if forward, err = e.hops(ctx, reads, route.Path); err != nil {
			return "", nil, err
		}
		raw["reachable"], raw["path"] = true, route.Path
		result = plural(len(route.Path)-1, "hop")
	} else {
		result = "none"
		note, words = pathStop(route, named[0], named[1], req.Style)
		if !route.Truncated {
			reverse, err := graph.FindPath(ctx, e.st, ends[1], ends[0], depth)
			if err != nil {
				return "", nil, err
			}
			if reverse.Path != nil {
				reversed = reverse.Path
				if back, err = e.hops(ctx, reads, reverse.Path); err != nil {
					return "", nil, err
				}
				// After a depth cut a longer path may still lead forward.
				only := "the reverse exists"
				if route.Ended {
					only = "only the reverse exists"
				}
				reverseNote = fmt.Sprintf("%s, %s leads to %s:", only, named[1], named[0])
			}
		}
	}

	if !req.Style.literal {
		steps := slices.Concat(route.Path, reversed)
		if req.Style.literal, err = e.namesLiteral(ctx, steps...); err != nil {
			return "", nil, err
		}
	}

	// A changed file, on the path or not, may hold a shorter one.
	head, err := e.headState(ctx)
	if err != nil {
		return "", nil, err
	}
	used := slices.Concat(forward.files, back.files)
	tree := e.worktreeState(ctx)
	index := tree.indexState()
	switch {
	case head == headOutdated:
		index, raw[outdatedField] = indexOutdated, OutdatedReason
	case head == store.HeadSyncStale || head == store.FreshnessPossiblyStale:
		index = indexBehind
	default:
		stampUnchecked(raw, tree.unchecked)
	}
	if index != indexFresh {
		raw["freshness"] = store.FreshnessPossiblyStale
	}
	var hits []any
	for _, f := range used {
		hits = append(hits, map[string]any{"file_path": f})
	}
	if len(hits) > 0 {
		raw["hits"] = hits
	}

	if len(spelling) > 0 && !slices.Contains(words, stateUnverified) {
		words = append(words, stateUnverified)
	}
	detail := ""
	if n := forward.uncertain; n > 0 {
		detail = fmt.Sprintf("; %d uncertain (?)", n)
	}
	if len(several) > 0 {
		detail += "; " + strings.Join(several, "; ")
	}
	render := func(sources bool) string {
		b.Reset()
		for _, line := range spelling {
			b.line("%s", line)
		}
		forward.write(&b, sources)
		for _, line := range []string{note, reverseNote} {
			if line != "" {
				b.line("%s", line)
			}
		}
		back.write(&b, sources)
		b.line("-- path of %s to %s: %s, %s", named[0], named[1], result, state(words, detail, index, req.Style))
		return b.String()
	}
	text := render(true)
	if m := req.Style.maxBytes; m > 0 && len(text) > m {
		short := render(false)
		req.Style.leave(len(text) - len(short))
		text = short
	}
	return text, raw, nil
}

// pathStop says how far a search without a path got, and what the state line
// says of it.
func pathStop(route graph.Route, from, to string, style CompactStyle) (note string, words []string) {
	got := func(n int, one, last, none string) string {
		if n == 0 {
			return none
		}
		return fmt.Sprintf("%s %s (one of the furthest: %s)", one, plural(n, "symbol"), last)
	}
	ahead := got(route.Reached, from+" leads to", route.Last, from+" leads to nothing")
	back := got(route.Leading, "to "+to+" lead", route.First, "nothing leads to "+to)
	switch {
	case route.Truncated:
		return fmt.Sprintf("search stopped at %d symbols, so a path may exist: %s; %s", graph.NodeBudget, ahead, back),
			[]string{"cut (traversal budget)"}
	case route.Ended:
		// Calls no edge resolves are not followed.
		return "no path: " + ahead + "; " + back, []string{stateUnverified}
	}
	depth := "args.depth"
	if style.CLI {
		depth = "--depth"
	}
	note = fmt.Sprintf("no path within depth %d: %s; %s", route.Depth, ahead, back)
	if route.Depth < graph.PathDepth {
		note += fmt.Sprintf("; %s up to %d", depth, graph.PathDepth)
	}
	return note, []string{"cut (depth " + strconv.Itoa(route.Depth) + ")"}
}

// hops is the edges of path, each at the first line that makes it.
func (e *Engine) hops(ctx context.Context, reads qnReads, path []string) (pathAnswer, error) {
	var out pathAnswer
	for i := 0; i+1 < len(path); i++ {
		from, to := path[i], path[i+1]
		rel, line, err := graph.Edge(ctx, e.st, from, to)
		if err != nil {
			return out, err
		}
		file := fileOfQN(from)
		if el, ok, err := elementByQN(ctx, reads, from); err != nil {
			return out, err
		} else if ok {
			file = el.FilePath
		}
		target, _, err := elementByQN(ctx, reads, to)
		if err != nil {
			return out, err
		}
		row, source := file, ""
		if line > 0 {
			row += ":" + strconv.Itoa(line)
			if source, err = reads.lineAt(ctx, file, line); err != nil {
				return out, err
			}
		}
		row += " " + strings.TrimPrefix(from, file+"::") + " -> " + strings.TrimPrefix(to, file+"::")
		if rel.RelType != "calls" {
			row += " " + rel.RelType
		}
		if why := siteDoubt(file, rel.Confidence, graph.IsInterfaceSpec(target)); why != "" && rel.RelType != "contains" {
			row += " ?" + why
			out.uncertain++
		}
		out.rows, out.sources = append(out.rows, row), append(out.sources, source)
		out.files = append(out.files, file)
	}
	return out, nil
}
