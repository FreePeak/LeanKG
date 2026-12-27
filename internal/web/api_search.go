package web

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"strings"

	"github.com/FreePeak/LeanKG/internal/core"
)

// searchLimit bounds the list the search box shows.
const searchLimit = 50

type searchHit struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"`
	Path string `json:"path"`
	Line int    `json:"line"`
}

// search is GET /api/search: the core search, ranked as an agent gets it,
// followed by the names that merely contain what was typed, which the core
// ladder (built for whole words) does not return.
func (h *apiH) search(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	params := r.URL.Query()
	q := strings.TrimSpace(params.Get("q"))
	elementType, filePath := params.Get("element_type"), params.Get("file_path")
	out, seen := []searchHit{}, map[string]bool{}
	add := func(e core.Element) {
		if len(out) == searchLimit || seen[e.QualifiedName] ||
			elementType != "" && e.ElementType != elementType || filePath != "" && !strings.Contains(e.FilePath, filePath) {
			return
		}
		seen[e.QualifiedName] = true
		out = append(out, searchHit{ID: e.QualifiedName, Name: e.Name, Kind: e.ElementType, Path: e.FilePath, Line: e.LineStart})
	}
	if q != "" {
		ranked, err := h.ranked(ctx, q)
		if err != nil {
			respondErr(w, err)
			return
		}
		for _, e := range ranked {
			add(e)
		}
		snap, err := loadSnapshot(ctx, h.engine)
		if err != nil {
			respondErr(w, err)
			return
		}
		low := strings.ToLower(q)
		var partial []core.Element
		for _, e := range snap.elements {
			if strings.Contains(strings.ToLower(e.Name), low) || strings.Contains(strings.ToLower(e.FilePath), low) {
				partial = append(partial, e)
			}
		}
		// Shortest names first: the closest to what was typed.
		sort.SliceStable(partial, func(i, j int) bool { return len(partial[i].Name) < len(partial[j].Name) })
		for _, e := range partial {
			add(e)
		}
	}
	respondEnvelope(w, http.StatusOK, okEnvelope(out))
}

// ranked is the answer of the core search for q.
func (h *apiH) ranked(ctx context.Context, q string) ([]core.Element, error) {
	resp, err := h.engine.Query(ctx, core.QueryRequest{Query: q, Limit: searchLimit})
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(resp["hits"])
	if err != nil {
		return nil, err
	}
	var hits []core.Element
	return hits, json.Unmarshal(raw, &hits)
}
