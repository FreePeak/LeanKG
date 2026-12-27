package graph

import (
	"context"
	"fmt"
	"testing"
)

// The node budget is for what depends on the seeds: a file with more elements
// than the budget still lists its dependents.
func TestImpactFromManySeeds(t *testing.T) {
	var seeds []string
	for i := range NodeBudget + 1 {
		seeds = append(seeds, fmt.Sprintf("s%04d", i))
	}
	st := openGraph(t, append([]string{"user"}, seeds...), [][2]string{{"user", "s0001"}})
	hits, bounds, err := ImpactFrom(context.Background(), st, seeds, 2, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != len(seeds)+1 || bounds.Truncated || hits[len(hits)-1].QN != "user" {
		t.Fatalf("%d hits, truncated %v; want every seed and then the user", len(hits), bounds.Truncated)
	}
}
