package core_test

import (
	"context"
	"testing"

	"github.com/FreePeak/LeanKG/internal/core"
	"github.com/FreePeak/LeanKG/internal/telemetry"
)

// A compact answer is stored under the outcome the JSON answer of the same
// question gets: only an unknown name is a zero_hit.
func TestCompactRelationsAreClassifiedAsJSONIs(t *testing.T) {
	src := "package p\n\nfunc Lonely() {}\n"
	for _, typ := range []string{"A", "B", "C", "D"} {
		src += "\ntype " + typ + " struct{}\n\nfunc (" + typ + ") Run() {}\n"
	}
	src += "\ntype E struct{}\n\nfunc (E) Stop() {}\n\ntype F struct{}\n\nfunc (F) Stop() {}\n"
	e := indexed(t, map[string]string{"go.mod": "module ex\n\ngo 1.24\n", "p/p.go": src})
	for _, verb := range []string{"callers", "callees", "impact"} {
		for _, seed := range []string{"Lonely", "p/p.go::Lonely", "Run", "Stop", "Nowhere"} {
			var got []string
			for _, format := range []string{core.FormatJSON, core.FormatCompact} {
				ans, err := e.QueryAnswer(context.Background(), core.QueryRequest{Action: verb, Query: seed, Format: format})
				c := telemetry.Classify(ans.Raw, err)
				got = append(got, c.Outcome)
			}
			want := telemetry.OutcomeOK
			if seed == "Nowhere" {
				want = telemetry.OutcomeZeroHit
			}
			if got[1] != want {
				t.Errorf("%s %s: json %s, compact %s, want %s", verb, seed, got[0], got[1], want)
			}
		}
	}
}

// What the budget cut from a compact answer is counted, and nothing else is.
func TestCompactBudgetCutIsCounted(t *testing.T) {
	e := runners(t, 30)
	for _, c := range []struct {
		req   core.QueryRequest
		small int
	}{
		{core.QueryRequest{Action: "callers", Query: "A.Run"}, 150},
		{core.QueryRequest{Action: "callers", Query: "Run"}, 150},
		{core.QueryRequest{Action: "context", Query: "p/p.go::A.Run"}, 100},
		{core.QueryRequest{Query: "useA00"}, 5},
	} {
		ask := func(budget int) core.Answer {
			c.req.Format, c.req.Args = core.FormatCompact, map[string]any{"token_budget": budget}
			ans, err := e.QueryAnswer(context.Background(), c.req)
			if err != nil {
				t.Fatal(err)
			}
			return ans
		}
		whole, cut := ask(100000), ask(c.small)
		if n := whole.Stats.SavedTokens(); n != 0 {
			t.Errorf("%s %s whole: %d tokens cut", c.req.Action, c.req.Query, n)
		}
		full := len(whole.Text) / 4
		if pre := cut.Stats.PreTruncationToken; cut.Stats.SavedTokens() != pre-len(cut.Text)/4 ||
			pre < full-2 || pre > full+30 || len(cut.Text) >= len(whole.Text) {
			t.Errorf("%s %s cut: stats %+v, %d bytes of %d", c.req.Action, c.req.Query, cut.Stats, len(cut.Text), len(whole.Text))
		}
	}
}
