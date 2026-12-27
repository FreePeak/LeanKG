package core

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/FreePeak/LeanKG/internal/graph"
)

// errFileNotIndexed answers an impact question about a file the index lacks.
var errFileNotIndexed = errors.New("file not in the index")

// fileSeeds is the elements defined in the indexed file query names, by
// repo-relative or absolute path. file is "" when query names no such file.
func (e *Engine) fileSeeds(ctx context.Context, query string) (file string, seeds []string, err error) {
	p := strings.TrimSpace(query)
	if p == "" || strings.Contains(p, "::") {
		return "", nil, nil
	}
	if filepath.IsAbs(p) && e.projectDir != "" {
		root, err := filepath.Abs(e.projectDir)
		if err != nil {
			return "", nil, err
		}
		if rel, err := filepath.Rel(root, p); err == nil && filepath.IsLocal(rel) {
			p = rel
		}
	}
	p = path.Clean(filepath.ToSlash(p))
	els, err := e.st.ElementsInFile(ctx, p)
	if err != nil || len(els) == 0 {
		return "", nil, err
	}
	for _, el := range els {
		seeds = append(seeds, el.QualifiedName)
	}
	return p, seeds, nil
}

// looksLikeFile tells a file path from pkg.Name or Type.Method.
func (e *Engine) looksLikeFile(q string) bool {
	ext := path.Ext(q)
	if ext == "" || strings.Contains(q, "::") || ext != strings.ToLower(ext) {
		return false
	}
	if strings.Contains(q, "/") {
		return true
	}
	if e.langsReg == nil {
		return ext == ".go"
	}
	_, known := e.langsReg.ExtOwner(ext)
	return known
}

// walkImpact is graph.Impact over every seed: each node once, at its smallest
// depth, ordered by (depth, qualified name).
func (e *Engine) walkImpact(ctx context.Context, reads qnReads, seeds []string, depth int) ([]graph.Hit, graph.Bounds, error) {
	var bounds graph.Bounds
	at := map[string]int{}
	for _, seed := range seeds {
		hits, b, err := graph.Impact(ctx, reads, seed, depth)
		if err != nil {
			return nil, bounds, err
		}
		bounds = graph.Bounds{Depth: b.Depth, Truncated: bounds.Truncated || b.Truncated}
		for _, h := range hits {
			if d, ok := at[h.QN]; !ok || h.Depth < d {
				at[h.QN] = h.Depth
			}
		}
	}
	out := make([]graph.Hit, 0, len(at))
	for qn, d := range at {
		out = append(out, graph.Hit{QN: qn, Depth: d})
	}
	slices.SortFunc(out, func(a, b graph.Hit) int { return cmp.Or(cmp.Compare(a.Depth, b.Depth), cmp.Compare(a.QN, b.QN)) })
	return out, bounds, nil
}

// impactPossible is the unresolved sites that could add a dependent: callers of
// the seeds, and of every hit the walk would still have expanded.
func (e *Engine) impactPossible(ctx context.Context, hits []graph.Hit, depth int, keep func(string) bool) (unresolvedSites, error) {
	var targets []string
	for _, h := range hits {
		if h.Depth < depth {
			targets = append(targets, h.QN)
		}
	}
	return e.possibleCallers(ctx, targets, keep)
}

// ImpactHits is the blast radius of a symbol, or of every element defined in a
// file; the seeds are listed at depth 0.
func (e *Engine) ImpactHits(ctx context.Context, query string, depth int) (hits []graph.Hit, truncated bool, err error) {
	file, seeds, err := e.fileSeeds(ctx, query)
	if err != nil {
		return nil, false, err
	}
	if file == "" {
		if seeds, _, _, err = e.resolveGraphSeeds(ctx, query); err != nil {
			return nil, false, err
		}
		seeds = seeds[:1]
	}
	hits, bounds, err := e.walkImpact(ctx, e.graphReads(), seeds, depth)
	switch {
	case errors.Is(err, graph.ErrUnknownNode) && e.looksLikeFile(query):
		return nil, false, fmt.Errorf("%w: %s", errFileNotIndexed, query)
	case errors.Is(err, graph.ErrUnknownNode):
		return nil, false, fmt.Errorf("graph: unknown node %q (not an element QN or indexed file)", query)
	}
	return hits, bounds.Truncated, err
}
