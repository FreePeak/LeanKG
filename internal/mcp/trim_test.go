package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// The advertised surface is in every model request, so it has a size budget.
func TestToolListStaysSmall(t *testing.T) {
	session := newTestServer(t)
	res, err := session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	if n := len(b); n > 5000 {
		t.Errorf("tools/list is %d bytes, budget 5000", n)
	}
	if n := len(session.InitializeResult().Instructions); n > 1500 {
		t.Errorf("instructions are %d bytes, budget 1500", n)
	}
}

// A default query answer carries no echo of the request, no empty field and no
// second copy of the provenance or of the caller names.
func TestQueryAnswerIsTrimmed(t *testing.T) {
	got := trimAnswer(map[string]any{
		"query": "Beta", "limit": 10, "action": "callers", "resolved": true,
		"scope": "all", "scope_applied": true, "filtered_out": 0, "site_limit": 50,
		"freshness": "fresh", "head_sync": "match", "indexed_at": int64(1), "guidance": "",
		"access":    map[string]any{"role": "admin", "via": "local", "restricted": false, "project": "p"},
		"retrieval": map[string]any{"rung": "graph", "reason": "callers from seed b.go::Beta", "scope": "all"},
		"seeds":     []string{"b.go::Beta"}, "seed_counts": map[string]int{"b.go::Beta": 1},
		"callers": []string{"a.go::Alpha"}, "sites": []string{"a.go:3 a.go::Alpha 0.8"},
		"total_sites": 1, "rel_types": []string{"calls"},
	}, "callers", false)
	b, _ := json.Marshal(got)
	if want := `{"action":"callers","freshness":"fresh","sites":["a.go:3 a.go::Alpha 0.8"],"total_sites":1}`; string(b) != want {
		t.Errorf("callers answer = %s\nwant %s", b, want)
	}

	// A caller with no site line stays listed, a doubtful state stays said, and
	// an empty result stays visible.
	got = trimAnswer(map[string]any{
		"callers": []string{"a.go::Alpha"}, "sites": []string{}, "total_sites": 0,
		"freshness": "possibly_stale", "head_sync": "stale", "resolved": false,
	}, "callers", false)
	b, _ = json.Marshal(got)
	if want := `{"callers":["a.go::Alpha"],"freshness":"possibly_stale","head_sync":"stale","resolved":false,"total_sites":0}`; string(b) != want {
		t.Errorf("doubtful answer = %s\nwant %s", b, want)
	}

	long := strings.Repeat("x", 300)
	hits := []any{map[string]any{"name": "A", "content": long}}
	got = trimAnswer(map[string]any{"hits": hits, "retrieval": map[string]any{"rung": "L1", "scope": "all"}}, "", false)
	if c := got["hits"].([]any)[0].(map[string]any)["content"].(string); len(c) > mcpSnippetBytes+len("…") {
		t.Errorf("snippet is %d bytes", len(c))
	}
	if hits[0].(map[string]any)["content"] != long {
		t.Error("trim changed the engine's answer in place")
	}
	if got := trimAnswer(map[string]any{"hits": []any{}}, "", false); got["hits"] == nil {
		t.Error("an empty hit list must stay")
	}
}
