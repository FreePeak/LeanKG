package web

import (
	"context"
	"encoding/json"
	"net/http"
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
		// At most searchLimit are shown, so as many matches always fill the list.
		partial, err := h.engine.ElementsContaining(ctx, q, elementType, filePath, searchLimit)
		if err != nil {
			respondErr(w, err)
			return
		}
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
		return nil, webRefusal(err)
	}
	raw, err := json.Marshal(resp["hits"])
	if err != nil {
		return nil, err
	}
	var hits []core.Element
	return hits, json.Unmarshal(raw, &hits)
}
