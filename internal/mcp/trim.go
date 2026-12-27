package mcp

import (
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/FreePeak/LeanKG/internal/store"
)

// mcpSnippetBytes caps the content snippet of a search hit in an MCP answer.
// The path and line range are on the hit, so the reader can open the rest.
const mcpSnippetBytes = 120

// keptWhenEmpty are the answer's payload keys: an empty one says "nothing
// found", which is the answer.
var keptWhenEmpty = map[string]bool{"hits": true, "impact": true, "path": true, "total_sites": true}

// trimAnswer drops from a query answer what the caller already knows or can
// read elsewhere in it: the echoed request, default values, empty fields and
// the second copy of names and provenance. Every dropped default has a
// non-default value that stays, so silence never hides a doubt. The engine's
// map is not changed. multiProject keeps the access block, which names the
// project that answered.
func trimAnswer(in map[string]any, action string, multiProject bool) map[string]any {
	out := maps.Clone(in)
	for _, k := range []string{"query", "limit", "site_limit"} {
		delete(out, k)
	}
	drop := func(k string, def any) {
		if v, ok := out[k]; ok && reflect.DeepEqual(v, def) {
			delete(out, k)
		}
	}
	drop("resolved", true)
	drop("reachable", false)
	drop("scope_applied", true)
	drop("scope", "all")
	drop("filtered_out", 0)
	drop("filtered_out", float64(0))
	if out["freshness"] == store.FreshnessFresh && out["head_sync"] == store.HeadSyncMatch {
		delete(out, "indexed_at")
	}
	drop("head_sync", store.HeadSyncMatch)
	if a, ok := out["access"].(map[string]any); ok && !multiProject && a["via"] == "local" && a["restricted"] == false && a["withheld"] == nil {
		delete(out, "access")
	}
	if r, ok := out["retrieval"].(map[string]any); ok {
		// A graph answer's reason restates the action and the seed.
		if r["rung"] == "graph" {
			delete(out, "retrieval")
		} else if r["scope"] == "all" {
			r = maps.Clone(r)
			delete(r, "scope")
			out["retrieval"] = r
		}
	}
	// One seed is resolved_query (or the request itself); several are the keys
	// of seed_counts.
	if seeds := reflect.ValueOf(out["seeds"]); seeds.Kind() == reflect.Slice {
		if seeds.Len() == 1 {
			delete(out, "seed_counts")
		}
		delete(out, "seeds")
	}
	if rel := reflect.ValueOf(out["rel_types"]); rel.Kind() == reflect.Slice && rel.Len() == 1 {
		delete(out, "rel_types")
	}
	for _, k := range []string{"callers", "callees"} {
		if namedBySites(out[k], out["sites"]) {
			delete(out, k)
		}
	}
	if _, ok := out["impact"]; ok {
		delete(out, "hits") // the older name of the same list
	}
	for k, v := range out {
		rv := reflect.ValueOf(v)
		empty := v == nil || (rv.Kind() == reflect.Slice || rv.Kind() == reflect.Map || rv.Kind() == reflect.String) && rv.Len() == 0
		if empty && !keptWhenEmpty[k] {
			delete(out, k)
		}
	}
	if action == "" || action == "search" || action == "fuzzy" || action == "semantic" {
		clipHits(out)
	}
	return out
}

// namedBySites reports whether every name of list has a site line.
func namedBySites(list, sites any) bool {
	names, lines := strs(list), strs(sites)
	if len(names) == 0 {
		return false
	}
	seen := map[string]bool{}
	for _, l := range lines {
		if f := strings.Fields(l); len(f) > 1 {
			seen[f[1]] = true
		}
	}
	return !slices.ContainsFunc(names, func(n string) bool { return !seen[n] })
}

// strs reads a string list from the engine's []string or a budget round trip's
// []any.
func strs(v any) []string {
	switch l := v.(type) {
	case []string:
		return l
	case []any:
		out := make([]string, 0, len(l))
		for _, e := range l {
			s, _ := e.(string)
			out = append(out, s)
		}
		return out
	}
	return nil
}

// clipHits shortens the snippets of a copy of the hits.
func clipHits(out map[string]any) {
	clip := func(h map[string]any) map[string]any {
		c, ok := h["content"].(string)
		if !ok || len(c) <= mcpSnippetBytes {
			return h
		}
		h = maps.Clone(h)
		h["content"] = store.ClipUTF8(c, mcpSnippetBytes) + "…"
		return h
	}
	switch hits := out["hits"].(type) {
	case []any:
		cp := slices.Clone(hits)
		for i, h := range cp {
			if m, ok := h.(map[string]any); ok {
				cp[i] = clip(m)
			}
		}
		out["hits"] = cp
	case []map[string]any:
		cp := slices.Clone(hits)
		for i, h := range cp {
			cp[i] = clip(h)
		}
		out["hits"] = cp
	}
}
