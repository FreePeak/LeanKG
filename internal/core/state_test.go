package core

import (
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/store"
)

// The state line has one word per state, and says complete only of a whole
// answer from a fresh index.
func TestRelationStateLine(t *testing.T) {
	row := []Relation{{File: "a.go", Lines: []int{3}, Symbol: "a.go::F", Rel: "calls", Depth: 1}}
	base := Relations{Seed: "s", Rows: row, Total: 1, LineTotal: 1, Head: store.HeadSyncMatch}
	for name, tc := range map[string]struct {
		change func(*Relations)
		want   string
	}{
		"whole":          {func(*Relations) {}, "1, complete; index fresh"},
		"possible":       {func(r *Relations) { r.PossibleTotal = 2 }, "1, possible=2; index fresh"},
		"at least":       {func(r *Relations) { r.PossibleTotal, r.PossibleAtLeast, r.PossibleTests = 2, true, 1 }, "1, possible>=2 (1 in tests); index fresh"},
		"unverified":     {func(r *Relations) { r.Unverified = true }, "1, not verified; index fresh"},
		"cut":            {func(r *Relations) { r.Total, r.LineTotal, r.Cut = 3, 4, true }, "3, cut to 1 (--limit 4 for all); index fresh"},
		"budget":         {func(r *Relations) { r.Partial = true }, "at least 1, cut (traversal budget); index fresh"},
		"behind":         {func(r *Relations) { r.Head = store.HeadSyncStale }, "1, not verified; index behind, run: leankg index ."},
		"possibly stale": {func(r *Relations) { r.Head = store.FreshnessPossiblyStale }, "1, not verified; index behind, run: leankg index ."},
		"changed files":  {func(r *Relations) { r.Dirty = 2 }, "1, not verified; index dirty"},
		"dropped rows":   {func(r *Relations) { r.Stale = 1 }, "1, not verified; index dirty"},
		"unresolved":     {func(r *Relations) { r.Uncommitted, r.UncommittedTotal = []string{"b.go:1 | F()"}, 1 }, "1, not verified; index dirty"},
	} {
		res := base
		tc.change(&res)
		out := renderRelations("callers", "s", CompactStyle{CLI: true}, res)
		lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
		want := "-- callers of s: " + tc.want
		if strings.HasSuffix(tc.want, "complete; index fresh") {
			want += "; every indexed file naming it checked, tests included"
		}
		if got := lines[len(lines)-1]; got != want {
			t.Errorf("%s:\n got %q\nwant %q", name, got, want)
		}
	}
}

// A search says its state only when there is something to say.
func TestSearchStateLine(t *testing.T) {
	for name, tc := range map[string]struct {
		resp map[string]any
		want string
	}{
		"whole":  {map[string]any{"freshness": "fresh"}, ""},
		"cut":    {map[string]any{"freshness": "fresh", "truncated": true}, "-- cut; index fresh\n"},
		"behind": {map[string]any{"freshness": "fresh", "head_sync": "stale"}, "-- not verified; index behind, run import action=repo\n"},
		"dirty":  {map[string]any{"freshness": "possibly_stale", "worktree": map[string]any{"dirty": true}}, "-- not verified; index dirty\n"},
		"old":    {map[string]any{"freshness": "possibly_stale", "truncated": true}, "-- cut; index behind, run import action=repo\n"},
	} {
		if got := searchState(tc.resp, CompactStyle{}, ""); got != tc.want {
			t.Errorf("%s: got %q want %q", name, got, tc.want)
		}
	}
}
