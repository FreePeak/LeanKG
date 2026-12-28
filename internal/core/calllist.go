package core

import (
	"context"
	"slices"

	"github.com/FreePeak/LeanKG/internal/graph"
)

// CallList is a callers or callees answer for one symbol in names and counts.
type CallList struct {
	Seeds     []string       // the symbols walked; none when the name is unknown
	Counts    map[string]int // call sites of each seed
	Names     []string       // the callers or callees, at most graphCallerLimit
	Truncated bool           // there are more names than Names holds
	Uncertain int            // listed sites that are not certain
}

// CallList is what the callers (incoming) or callees answer names for symbol,
// without what that answer reads besides: the source line of each site, and the
// files that may hold a call the index did not resolve. Those cost far more
// than the graph does, and a map asks about hundreds of symbols.
func (e *Engine) CallList(ctx context.Context, symbol string, incoming bool) (CallList, error) {
	var none CallList
	if err := e.rebuilding(ctx); err != nil {
		return none, err
	}
	seeds, _, _, err := e.resolveGraphSeeds(ctx, symbol)
	if err != nil {
		return none, err
	}
	if other, err := e.unindexedSpelling(ctx, symbol, seeds); err != nil || other {
		return none, err
	}
	if ok, err := e.seedsResolved(ctx, seeds); err != nil || !ok {
		return none, err
	}
	keep, _, err := graphScope("")
	if err != nil {
		return none, err
	}
	walk, bySeed, cut, err := e.walkSites(ctx, seeds, incoming, "")
	if err != nil {
		return none, err
	}
	reads := e.graphReads()
	if incoming {
		p := e.pendingFor(ctx, e.changedFiles(ctx), seeds[0])
		if _, err := movedSites(ctx, reads, p, bySeed, map[string]string{}); err != nil {
			return none, err
		}
	}
	var specSites []graph.Site
	if len(seeds) == 1 {
		el, ok, err := elementByQN(ctx, reads, seeds[0])
		if err != nil {
			return none, err
		}
		if ok && graph.IsInterfaceSpec(el) {
			specSites = bySeed[seeds[0]]
		}
	}
	bySeed = keepSiteFiles(bySeed, keep)
	sites := graph.UnionSites(walk, bySeed)
	out := CallList{Seeds: walk, Counts: seedCounts(walk, bySeed), Uncertain: uncertainSites(graph.LinedSites(sites), incoming, specSites)}
	names, over := cappedNames(graph.SiteEnds(sites))
	// cut: an interface spec dispatches through more symbols than were walked.
	out.Names, out.Truncated = names, over || cut
	return out, nil
}

// cappedNames cuts the names a callers or callees answer lists, and says so.
func cappedNames(names []string) ([]string, bool) {
	if len(names) > graphCallerLimit {
		return names[:graphCallerLimit], true
	}
	return names, false
}

// uncertainSites counts the sites that are not certain calls. specSites are the
// ones of an interface spec, which a caller walk reaches through it.
func uncertainSites(lined []graph.Site, incoming bool, specSites []graph.Site) int {
	n := 0
	for _, s := range lined {
		if siteDoubt(s.File, s.Confidence, !incoming || slices.Contains(specSites, s)) != "" {
			n++
		}
	}
	return n
}
