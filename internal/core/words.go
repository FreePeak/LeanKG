package core

import (
	"context"

	"github.com/FreePeak/LeanKG/internal/store"
)

const (
	weakTail      = 0.3 // a hit below this fraction of the top score is dropped
	minRankedHits = 5   // hits the tail cut always leaves
)

// strongHits drops the weak tail of a ranking of several words: an unrelated
// hit costs the agent more than one it has to ask for. It runs after the
// caller's filter, so the top score is one of the hits answered. The scores are
// bm25's, where the best is the most negative.
func strongHits(matches []store.FuzzyMatch) []store.FuzzyMatch {
	for i := minRankedHits; i < len(matches); i++ {
		if matches[i].Score > weakTail*matches[0].Score {
			return matches[:i]
		}
	}
	return matches
}

// wordReporter is the store capability behind the `words` part; the SQLite
// store has it, the PostgreSQL one does not (its answers carry no part).
type wordReporter interface {
	QueryWords(ctx context.Context, query string) (store.QueryWords, error)
}

// addWords names the query words this index does not hold, with the existing
// names nearest to the guessed identifiers among them, so a second query can be
// aimed. Nothing is added when every word exists.
func (e *Engine) addWords(ctx context.Context, q string, resp map[string]any) error {
	r, ok := e.st.(wordReporter)
	if !ok {
		return nil
	}
	w, err := r.QueryWords(ctx, q)
	if err != nil || len(w.NotFound) == 0 {
		return err
	}
	part := map[string]any{"not_found": w.NotFound}
	if len(w.Similar) > 0 {
		part["similar"] = w.Similar
	}
	resp["words"] = part
	return nil
}
