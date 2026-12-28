package core

import (
	"context"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"strings"

	"github.com/FreePeak/LeanKG/internal/graph"
)

// ErrFileNotIndexed answers an impact question about a file the index lacks.
var ErrFileNotIndexed = errors.New("file not in the index")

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

// possibleTargets is how many dependents, or a file's every element when it has
// more, are checked for unresolved callers. Each costs a read of its callers.
const possibleTargets = 200

// impactPossible is the unresolved sites that could add a dependent: callers of
// the seeds and of the dependents above the last level. A dependent of one of
// them belongs to the answer.
func (e *Engine) impactPossible(ctx context.Context, hits []graph.Hit, bounds graph.Bounds, keep func(string) bool) (unresolvedSites, error) {
	ask := impactSought(hits, bounds)
	out, err := e.findCallers(ctx, ask.targets, keep)
	if err == nil {
		err = e.orderSites(ctx, &out, ask)
	}
	return out, err
}

// impactSought is what impactPossible searches for.
func impactSought(hits []graph.Hit, bounds graph.Bounds) *sought {
	var targets []string
	seeds := 0
	for _, h := range hits {
		if h.Depth < bounds.Depth {
			targets = append(targets, h.QN)
		}
		if h.Depth == 0 {
			seeds++
		}
	}
	checked := min(len(targets), max(possibleTargets, seeds))
	return &sought{targets: targets[:checked], asked: targets[:seeds], then: func(out *unresolvedSites) {
		out.AtLeast = bounds.Truncated || checked < len(targets)
		// None found among the checked ones says nothing about the rest.
		out.Unverified = out.Unverified || out.AtLeast && out.Total == 0
	}}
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
	hits, bounds, err := graph.ImpactFrom(ctx, impactReads(e.graphReads(), seeds, depth), seeds, depth, nil)
	switch {
	case errors.Is(err, graph.ErrUnknownNode) && e.looksLikeFile(query):
		return nil, false, fmt.Errorf("%w: %s", ErrFileNotIndexed, query)
	case errors.Is(err, graph.ErrUnknownNode):
		names, derr := e.didYouMean(ctx, query)
		if derr != nil {
			return nil, false, derr
		}
		return nil, false, &UnknownSymbolError{Symbol: query, Suggestions: names}
	}
	return hits, bounds.Truncated, err
}
