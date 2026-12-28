package core

import "github.com/FreePeak/LeanKG/internal/store"

const (
	weakTail      = 0.3 // a hit below this fraction of the top score is dropped
	minRankedHits = 5   // hits the tail cut always leaves
)

// weakLeftOut is the answer key that counts the hits strongHits dropped. Only
// the compact form says it: the keys of the JSON answer stay as they are.
const weakLeftOut = "weaker_left_out"

// wholeRanking is the answer key that asks the keyword rung for its whole
// ranking; Query removes it.
const wholeRanking = "whole_ranking"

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
