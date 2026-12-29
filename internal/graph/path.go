package graph

import (
	"context"
	"slices"

	"github.com/FreePeak/LeanKG/internal/store"
)

// PathDepth is the edges a path search follows when the caller names none, and
// the most it follows. NodeBudget, not the depth, bounds its time: the search
// grows from both ends.
const PathDepth = 32

// Route is how a path search ended.
type Route struct {
	// Path is a shortest chain of edges, followed in their direction, from one
	// of the sources to one of the targets, both included. Nil when none was
	// found.
	Path []string
	Bounds
	// Reached is the symbols the sources lead to and Last one of the furthest;
	// Leading and First are the same from the targets back.
	Reached, Leading int
	Last, First      string
	// Ended says the whole graph was walked from one end: there is no path, and
	// no deeper search would find one.
	Ended bool
}

// ShortestPath finds the shortest chain of edges from from to to, followed in
// their direction, inclusive of both endpoints. Returns nil (no error) when
// unreachable. maxDepth is as FindPath takes it.
func ShortestPath(ctx context.Context, st graphStore, from, to string, maxDepth int) ([]string, Bounds, error) {
	route, err := FindPath(ctx, st, []string{from}, []string{to}, maxDepth)
	return route.Path, route.Bounds, err
}

// side is one end of a path search: each node it reached and the node it was
// reached from, "" at its seeds.
type side struct {
	from     map[string]string
	frontier []string
	last     string // one of the furthest nodes
	next     func(context.Context, graphStore, string) ([]string, error)
}

func newSide(seeds []string, next func(context.Context, graphStore, string) ([]string, error)) *side {
	// In the order given: among paths of one length, the first seeds win.
	s := &side{from: map[string]string{}, next: next}
	for _, qn := range seeds {
		if _, ok := s.from[qn]; !ok {
			s.from[qn], s.frontier = "", append(s.frontier, qn)
		}
	}
	return s
}

// chain is the nodes from qn back to a seed of the side.
func (s *side) chain(qn string) []string {
	out := []string{qn}
	for p := s.from[qn]; p != ""; p = s.from[p] {
		out = append(out, p)
	}
	return out
}

// FindPath searches level by level from the sources and from the targets,
// always growing the smaller side, so that a symbol thousands of others use
// does not have to be walked. maxDepth <= 0 is PathDepth, and no more than it
// is followed. A search that would hold more than NodeBudget nodes stops and
// reports Truncated: whether a path exists is then unknown.
func FindPath(ctx context.Context, st graphStore, from, to []string, maxDepth int) (Route, error) {
	if maxDepth <= 0 || maxDepth > PathDepth {
		maxDepth = PathDepth
	}
	route := Route{Bounds: Bounds{Depth: maxDepth}}
	for _, seed := range slices.Concat(from, to) {
		ok, err := Known(ctx, st, seed)
		if err != nil {
			return route, err
		}
		if !ok {
			return route, ErrUnknownNode
		}
	}
	ahead, back := newSide(from, successors), newSide(to, predecessors)
	for _, qn := range ahead.frontier {
		if _, ok := back.from[qn]; ok {
			route.Path = []string{qn}
			return route, nil
		}
	}
	for d := 0; d < maxDepth && len(ahead.frontier) > 0 && len(back.frontier) > 0; d++ {
		grow, other := ahead, back
		if len(back.frontier) < len(ahead.frontier) {
			grow, other = back, ahead
		}
		var level []string
		for _, node := range grow.frontier {
			neighbors, err := grow.next(ctx, st, node)
			if err != nil {
				return route, err
			}
			for _, nb := range neighbors {
				if _, seen := grow.from[nb]; seen {
					continue
				}
				grow.from[nb] = node
				// Every meeting of one level makes a path of the same length,
				// so the first one is a shortest.
				if _, met := other.from[nb]; met {
					path := ahead.chain(nb)
					slices.Reverse(path)
					route.Path = append(path, back.chain(nb)[1:]...)
					return route, nil
				}
				level = append(level, nb)
				if len(ahead.from)+len(back.from) > NodeBudget {
					route.Truncated = true
					route.describe(ahead, back)
					return route, nil
				}
			}
		}
		slices.Sort(level)
		if len(level) > 0 {
			grow.last = level[0]
		}
		grow.frontier = level
	}
	route.Ended = len(ahead.frontier) == 0 || len(back.frontier) == 0
	route.describe(ahead, back)
	return route, nil
}

// describe says how far each end of a search that found no path got.
func (r *Route) describe(ahead, back *side) {
	r.Reached, r.Last = len(ahead.from), ahead.last
	r.Leading, r.First = len(back.from), back.last
	for qn, p := range ahead.from {
		if p == "" && qn != "" {
			r.Reached--
		}
	}
	for qn, p := range back.from {
		if p == "" && qn != "" {
			r.Leading--
		}
	}
}

// predecessors is the sources of the edges into node that are dependencies,
// deduplicated and sorted.
func predecessors(ctx context.Context, st graphStore, node string) ([]string, error) {
	return ends(ctx, node, st.Incoming, func(r store.Relationship) string { return r.Source })
}

// successors is the targets of node's outgoing edges, deduplicated and sorted.
func successors(ctx context.Context, st graphStore, node string) ([]string, error) {
	return ends(ctx, node, st.Outgoing, func(r store.Relationship) string { return r.Target })
}

func ends(ctx context.Context, node string, edges func(context.Context, string) ([]store.Relationship, error), far func(store.Relationship) string) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	rels, err := edges(ctx, node)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, r := range rels {
		if !notDependencies[r.RelType] {
			out = append(out, far(r))
		}
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}

// Edge is the edge that takes a path from from to to, and the first line that
// makes it, 0 when the edge has none: a call before any other use, and the
// surer before the less sure.
func Edge(ctx context.Context, st graphStore, from, to string) (store.Relationship, int, error) {
	rels, err := st.Outgoing(ctx, from)
	if err != nil {
		return store.Relationship{}, 0, err
	}
	rank := func(rel string) int {
		if i := slices.Index([]string{relCalls, relReferences}, rel); i >= 0 {
			return i
		}
		return 2
	}
	var best store.Relationship
	line := 0
	for _, r := range rels {
		if r.Target != to || notDependencies[r.RelType] {
			continue
		}
		at := 0
		if lines := callLines(r.Metadata); len(lines) > 0 {
			at = lines[0]
		}
		if best.RelType == "" || rank(r.RelType) < rank(best.RelType) ||
			rank(r.RelType) == rank(best.RelType) && r.Confidence > best.Confidence {
			best, line = r, at
		}
	}
	return best, line, nil
}
