package web

import (
	"context"
	"regexp"
	"slices"
	"strings"

	"github.com/FreePeak/LeanKG/internal/core"
	"github.com/FreePeak/LeanKG/internal/graph"
)

// relationQuestions are the NL phrasings that ask for a relation, not for a
// neighbourhood. Each captures one symbol or file path.
var relationQuestions = []struct {
	action string
	re     *regexp.Regexp
}{
	{"callers", regexp.MustCompile(`(?i)^(?:(?:who|what)\s+(?:calls|uses)|callers\s+(?:of\s+)?)\s*(\S+?)\s*\?*$`)},
	{"impact", regexp.MustCompile(`(?i)^(?:what\s+breaks\s+if\s+i\s+change|(?:who|what)\s+depends\s+on|impact\s+of)\s+(\S+?)\s*\?*$`)},
}

type relationSummary struct {
	Action          string   `json:"action"`
	Total           int      `json:"total"`
	SeedsUsed       any      `json:"seeds_used,omitempty"`
	PossibleCallers []string `json:"possible_callers,omitempty"`
	PossibleTotal   any      `json:"possible_total,omitempty"`
	Guidance        any      `json:"guidance,omitempty"`
}

// relationQuestion answers a relation question with the query action itself, so
// the NL endpoint and /api/query cannot disagree. ok is false for any other
// question.
func (h *apiH) relationQuestion(ctx context.Context, question string, budget int, maxDepth *int) (*queryGraphResult, bool, error) {
	for _, q := range relationQuestions {
		m := q.re.FindStringSubmatch(question)
		if m == nil {
			continue
		}
		req := core.QueryRequest{Action: q.action, Query: strings.Trim(m[1], "`\"'"), Limit: 200}
		if maxDepth != nil && q.action == "impact" {
			req.Args = map[string]any{"depth": *maxDepth}
		}
		resp, err := h.engine.Query(ctx, req)
		if err != nil {
			return nil, true, webRefusal(err)
		}
		snap, err := loadSnapshot(ctx, h.engine)
		if err != nil {
			return nil, true, err
		}
		return relationResult(snap, question, budget, req, resp), true, nil
	}
	return nil, false, nil
}

// guidance is what a relation answer tells its reader beside the rows: the
// guidance and the files that were not read. nil when there is neither.
func guidance(resp map[string]any) any {
	said, _ := resp["guidance"].(string)
	unread, _ := resp["not_searched"].(string)
	if text := strings.TrimSpace(said + "\n" + unread); text != "" {
		return text
	}
	return nil
}

func relationResult(snap *snapshot, question string, budget int, req core.QueryRequest, resp map[string]any) *queryGraphResult {
	seeds := []string{}
	if ok, _ := resp["resolved"].(bool); ok {
		seeds, _ = resp["seeds"].([]string)
	}
	var others []string
	rel := "calls"
	if req.Action == "impact" {
		rel = "impacts"
		hits, _ := resp["impact"].([]graph.Hit)
		for _, h := range hits {
			switch {
			case h.Depth == 0:
				seeds = append(seeds, h.QN)
			default:
				others = append(others, h.QN)
			}
		}
		if file, ok := resp["file"].(string); ok {
			seeds = []string{file}
		}
	} else {
		others, _ = resp["callers"].([]string)
	}
	summary := &relationSummary{Action: req.Action, Total: len(others), SeedsUsed: resp["seeds_used"], PossibleTotal: resp["possible_total"], Guidance: guidance(resp)}
	summary.PossibleCallers, _ = resp["possible_callers"].([]string)

	target := req.Query
	if len(seeds) == 1 {
		target = seeds[0]
	}
	result := &queryGraphResult{Question: question, Seeds: seeds, Hops: 1, TokenBudget: budget, Relation: summary, Edges: []queryGraphEdge{}}
	node := func(qn string, seed bool) queryGraphNode {
		n := queryGraphNode{QualifiedName: qn, Name: qn, IsSeed: seed}
		if e, ok := snap.byQN[qn]; ok {
			n.Name, n.ElementType, n.FilePath = e.Name, e.ElementType, e.FilePath
		}
		return n
	}
	for _, qn := range seeds {
		result.Nodes = append(result.Nodes, node(qn, true))
	}
	for _, qn := range others {
		if !slices.Contains(seeds, qn) {
			result.Nodes = append(result.Nodes, node(qn, false))
		}
		result.Edges = append(result.Edges, queryGraphEdge{From: qn, To: target, RelType: rel})
	}
	// Cut from the end, never by confidence: the total says what was left out.
	for estimateTokens(result) > budget && len(result.Edges) > 0 {
		result.Edges = result.Edges[:len(result.Edges)-1]
		result.Nodes = result.Nodes[:len(result.Nodes)-1]
		result.Truncated = true
	}
	result.TokensEstimate = estimateTokens(result)
	return result
}
