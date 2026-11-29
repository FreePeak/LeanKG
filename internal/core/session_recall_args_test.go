package core

import (
	"context"
	"reflect"
	"testing"

	"github.com/FreePeak/LeanKG/internal/memory"
)

// TestSessionRecallHonoursArgsQuery pins that query{action:"memory"} with
// args.command=session_recall reads the search text from args.query when the
// top-level query is empty. The router used to pass only req.Query, so an agent
// that nested the term under args got no recall for it.
func TestSessionRecallHonoursArgsQuery(t *testing.T) {
	ctx := context.Background()
	e, mem := newEngine(t)
	const bank = "my-notes"
	if err := mem.RetainRaw(ctx, bank, []memory.Entry{
		{Content: "alpha widget"},
		{Content: "beta gadget"},
	}); err != nil {
		t.Fatal(err)
	}

	want, err := mem.RecallBanks(ctx, []string{bank}, "gadget", 8)
	if err != nil {
		t.Fatal(err)
	}
	out, err := e.Query(ctx, QueryRequest{
		Action: "memory",
		Args:   map[string]any{"command": "session_recall", "query": "gadget", "bank": bank},
	})
	if err != nil {
		t.Fatal(err)
	}
	got, ok := out["memories"].([]memory.RankedMemory)
	if !ok {
		t.Fatalf("memories: got %T, want []memory.RankedMemory", out["memories"])
	}
	if !reflect.DeepEqual(rankedContents(got), rankedContents(memory.RankEntries(want))) {
		t.Fatalf("session_recall with args.query=gadget:\n got  %v\n want %v (recall for gadget)",
			rankedContents(got), rankedContents(memory.RankEntries(want)))
	}
}

func rankedContents(rows []memory.RankedMemory) []string {
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.Content)
	}
	return out
}
