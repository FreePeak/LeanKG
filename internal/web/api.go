// Package web additionally serves the legacy dashboard API (the 11 JSON
// endpoints ui-v2/src/services/backend-client.ts calls) over the Go engine.
// Ported from the deleted Rust web layer (src/web/handlers.rs,
// src/web/query_graph_api.rs, src/web/file_resolve.rs) and
// src/graph/{nl_query,clustering}.rs; the ApiEnvelope shape matches
// ui-v2/src/lib/normalize.ts:
//
//	{"success": bool, "data": <T>|null, "error": string|null}
package web

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/FreePeak/LeanKG/internal/core"
	"github.com/FreePeak/LeanKG/internal/errs"
	"github.com/FreePeak/LeanKG/internal/httpx"
	"github.com/FreePeak/LeanKG/internal/memory"
)

// apiEnvelope is the JSON shape ui-v2 unwrapEnvelope expects. Code is the
// stable catalog token of a failed call, the same field REST carries.
type apiEnvelope struct {
	Success bool    `json:"success"`
	Data    any     `json:"data"`
	Error   *string `json:"error"`
	Code    string  `json:"code,omitempty"`
}

func okEnvelope(data any) apiEnvelope { return apiEnvelope{Success: true, Data: data} }

func failEnvelope(msg string) apiEnvelope { return apiEnvelope{Error: &msg} }

// respondEnvelope writes env with the given status.
func respondEnvelope(w http.ResponseWriter, status int, env apiEnvelope) {
	httpx.WriteJSON(w, status, env)
}

// respondErr answers a failed call with the status the shared error table
// gives err, and the catalog code when err has one.
func respondErr(w http.ResponseWriter, err error) {
	msg := httpx.Message(err)
	respondEnvelope(w, httpx.StatusFor(err), apiEnvelope{Error: &msg, Code: httpx.CodeOf(err)})
}

// APIHandler serves the dashboard API the embedded ui-v2 build calls. It is
// mounted alongside Handler() on the -ui address:
//
//	mux := http.NewServeMux()
//	mux.Handle("/api/", web.APIHandler(engine, mem))
//	mux.Handle("/", web.Handler())
//
// One handler serves one project: the directory is derived from the engine's
// store path (or the memory root). Options let a multi-project server
// (LEANKG_PROJECT_DIRS) teach the handler about the projects it serves, so
// /api/project/switch answers truthfully instead of refusing by assumption.
// APIOption configures an APIHandler.
type APIOption func(*apiH)

// WithProjectSwitcher makes POST /api/project/switch answer for the projects a
// multi-project server actually serves: fn resolves an absolute path to that
// project's canonical dir for the caller in ctx. It returns a PermissionDenied
// error for a project the caller's grant withholds. Without it the handler keeps
// the single-project posture (and says so accurately).
func WithProjectSwitcher(fn func(ctx context.Context, path string) (string, error)) APIOption {
	return func(h *apiH) { h.switcher = fn }
}

// WithProjectDir overrides the served project directory (per-project mounts).
func WithProjectDir(dir string) APIOption {
	return func(h *apiH) { h.projectDir = dir }
}

func APIHandler(engine *core.Engine, mem *memory.Memory, opts ...APIOption) http.Handler {
	h := &apiH{engine: engine, mem: mem, projectDir: deriveProjectDir(engine, mem)}
	for _, opt := range opts {
		opt(h)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/index/status", h.indexStatus)
	mux.HandleFunc("POST /api/query", h.query)
	mux.HandleFunc("POST /api/query-graph", h.queryGraph)
	mux.HandleFunc("GET /api/search", h.search)
	mux.HandleFunc("GET /api/file", h.getFile)
	mux.HandleFunc("GET /api/graph/clusters", h.graphClusters)
	mux.HandleFunc("GET /api/graph/report", h.graphReport)
	mux.HandleFunc("GET /api/graph/children", h.graphChildren)
	mux.HandleFunc("GET /api/graph/expand-service", h.graphExpandService)
	mux.HandleFunc("GET /api/graph/service-topology", h.serviceTopology)
	mux.HandleFunc("POST /api/project/switch", h.projectSwitch)
	// Unknown /api/* route: a JSON 404, never the SPA shell (the dashboard's
	// fetch handlers read body.error for non-2xx responses).
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		respondEnvelope(w, http.StatusNotFound, failEnvelope("not found: "+r.URL.Path))
	})
	return httpx.Guard(mux)
}

// apiH carries the engine plus the single project root the dashboard serves.
type apiH struct {
	switcher   func(ctx context.Context, path string) (string, error)
	engine     *core.Engine
	mem        *memory.Memory
	projectDir string
}

// deriveProjectDir recovers the project root from the engine wiring: the
// engine's own project directory when it has one, else the memory root at
// <project>/.leankg/memory. The store path itself no longer carries the
// project (the shared store is $LEANKG_HOME/leankg.db), so the old suffix
// probe is only a fallback for a legacy per-project store. Empty when none
// applies; disk-dependent endpoints then degrade gracefully.
func deriveProjectDir(engine *core.Engine, mem *memory.Memory) string {
	if engine != nil {
		if dir := engine.ProjectDir(); dir != "" {
			return dir
		}
	}
	if mem != nil {
		if dir := projectDirFromSuffix(mem.Root(), "/.leankg/memory"); dir != "" {
			return dir
		}
	}
	if engine != nil {
		if dir := projectDirFromSuffix(engine.DBPath(), "/.leankg/leankg.db"); dir != "" {
			return dir
		}
	}
	return ""
}

func projectDirFromSuffix(path, suffix string) string {
	if path == "" || !strings.HasSuffix(path, suffix) {
		return ""
	}
	dir := strings.TrimSuffix(path, suffix)
	if dir == "" {
		return ""
	}
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return ""
	}
	return dir
}

// --- shared response types (serde field names from the Rust handlers) ---

type nodeProperties struct {
	Name        string `json:"name"`
	FilePath    string `json:"filePath"`
	ElementType string `json:"elementType"`
}

type graphNode struct {
	ID         string         `json:"id"`
	Label      string         `json:"label"`
	Properties nodeProperties `json:"properties"`
}

type graphRelationship struct {
	ID              string `json:"id"`
	SourceID        string `json:"sourceId"`
	TargetID        string `json:"targetId"`
	RelType         string `json:"type"`
	ConfidenceLabel string `json:"confidenceLabel"`
}

func newGraphRelationship(sourceID, targetID, relType, confidenceLabel string) graphRelationship {
	relType = strings.ToUpper(relType)
	return graphRelationship{
		ID:              sourceID + "_" + relType + "_" + targetID,
		SourceID:        sourceID,
		TargetID:        targetID,
		RelType:         relType,
		ConfidenceLabel: confidenceLabel,
	}
}

func relFromStore(r core.Relationship) graphRelationship {
	return newGraphRelationship(r.Source, r.Target, r.RelType, confidenceLabelFor(r))
}

// graphFilterInfo mirrors the Rust GraphFilterInfo.
type graphFilterInfo struct {
	TestsFiltered int    `json:"tests_filtered"`
	Message       string `json:"message"`
}

// graphData mirrors the Rust GraphData (has_more serialized camelCase).
type graphData struct {
	Nodes         []graphNode         `json:"nodes"`
	Relationships []graphRelationship `json:"relationships"`
	Filtered      *graphFilterInfo    `json:"filtered"`
	HasMore       bool                `json:"hasMore"`
}

// confidenceLabelFor ports graph/provenance.rs confidence_label_for:
// resolution_method overrides, then the confidence threshold ladder.
func confidenceLabelFor(r core.Relationship) string {
	method, _ := r.Metadata["resolution_method"].(string)
	switch {
	case method == "typed":
		return "EXTRACTED"
	case method == "name" && r.Confidence >= 0.8:
		return "EXTRACTED"
	case method == "name_file_hint" && r.Confidence >= 0.6:
		return "INFERRED"
	case method == "name":
		return "INFERRED"
	case method == "unresolved":
		return "AMBIGUOUS"
	case r.Confidence >= 0.8:
		return "EXTRACTED"
	case r.Confidence >= 0.5:
		return "INFERRED"
	default:
		return "AMBIGUOUS"
	}
}

// graphSource is the read the graph endpoints work from. *core.Engine serves
// it; the web package never reaches the store directly.
type graphSource interface {
	GraphElements(ctx context.Context) ([]core.Element, error)
	GraphRelationships(ctx context.Context) ([]core.Relationship, error)
}

// --- snapshot: every endpoint works off one ordered element read ---

type elementSet map[string]core.Element

type snapshot struct {
	elements []core.Element
	byQN     elementSet
}

func loadSnapshot(ctx context.Context, src graphSource) (*snapshot, error) {
	els, err := src.GraphElements(ctx)
	if err != nil {
		return nil, err
	}
	byQN := make(elementSet, len(els))
	for _, e := range els {
		byQN[e.QualifiedName] = e
	}
	return &snapshot{elements: els, byQN: byQN}, nil
}

func (s *snapshot) count() int { return len(s.elements) }

// isMegaGraph ports the Rust mega probe: more elements than the cache
// threshold (LEANKG_MAX_CACHE_ELEMENTS, default 50_000).
func (s *snapshot) isMegaGraph() bool { return s.count() > maxCacheElements() }

func maxCacheElements() int {
	if v := os.Getenv("LEANKG_MAX_CACHE_ELEMENTS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return n
		}
	}
	return 50_000
}

// --- handlers ---

// indexStatus adapts core.Status to the legacy dashboard shape. The counts
// come from core; the indexing fields are web-only and fixed, because the Go
// serve process does not run background reindexing.
func (h *apiH) indexStatus(w http.ResponseWriter, r *http.Request) {
	st, err := h.engine.Status(r.Context())
	if err != nil {
		respondErr(w, indexStatusError(err))
		return
	}
	pp := h.projectDir
	data := map[string]any{
		"is_indexing":        false,
		"progress_percent":   0,
		"current_file":       "",
		"total_files":        0,
		"indexed_files":      0,
		"element_count":      st["elements"],
		"relationship_count": st["relationships"],
		"project_path":       &pp,
	}
	respondEnvelope(w, http.StatusOK, okEnvelope(data))
}

// indexStatusError gives an unreadable index the 503 the UI onboarding branches
// on. A failure already carrying a code keeps it.
func indexStatusError(err error) error {
	if httpx.CodeOf(err) != "" {
		return err
	}
	return errs.NewError(errs.IndexUnavailable, err.Error(), "")
}

func (h *apiH) query(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Query  string         `json:"query"`
		Params map[string]any `json:"params"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		respondErr(w, err)
		return
	}
	qr, err := core.DecodeQueryParams(req.Query, req.Params)
	if err != nil {
		respondErr(w, err)
		return
	}
	ans, err := h.engine.QueryAnswer(r.Context(), qr)
	if err != nil {
		respondErr(w, err)
		return
	}
	respondEnvelope(w, http.StatusOK, okEnvelope(map[string]any{"result": ans.Body}))
}

func (h *apiH) search(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := strings.ToLower(r.URL.Query().Get("q"))
	elementType := r.URL.Query().Get("element_type")
	filePath := r.URL.Query().Get("file_path")

	snap, err := loadSnapshot(ctx, h.engine)
	if err != nil {
		respondErr(w, err)
		return
	}
	out := make([]core.Element, 0, len(snap.elements))
	for _, e := range snap.elements {
		if q != "" &&
			!strings.Contains(strings.ToLower(e.QualifiedName), q) &&
			!strings.Contains(strings.ToLower(e.Name), q) &&
			!strings.Contains(strings.ToLower(e.FilePath), q) {
			continue
		}
		if elementType != "" && e.ElementType != elementType {
			continue
		}
		if filePath != "" && !strings.Contains(e.FilePath, filePath) {
			continue
		}
		out = append(out, e)
	}
	respondEnvelope(w, http.StatusOK, okEnvelope(out))
}

// --- /api/project/switch ---

func (h *apiH) projectSwitch(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req struct {
		Path      string `json:"path"`
		GithubURL string `json:"github_url"`
		Reindex   bool   `json:"reindex"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		respondErr(w, err)
		return
	}
	if req.GithubURL != "" {
		// The Rust engine cloned the repo here; the Go engine keeps repository
		// acquisition in internal/sources, reachable from the CLI.
		respondEnvelope(w, http.StatusBadRequest, failEnvelope(fmt.Sprintf(
			"github_url switching is not supported by this listener; acquire the repository with `leankg index --source git+%s --ref-name <ref> <dir>` and serve that directory",
			req.GithubURL)))
		return
	}
	if req.Path == "" {
		respondEnvelope(w, http.StatusBadRequest, failEnvelope("Either path or github_url must be provided"))
		return
	}
	path := strings.TrimSpace(req.Path)
	if path == "/" || path == "" {
		respondEnvelope(w, http.StatusBadRequest, failEnvelope("Invalid project path: filesystem root is not a LeanKG project"))
		return
	}
	abs := path
	if a, err := filepath.Abs(path); err == nil {
		abs = a
	}
	// Any other root goes through the injected switcher, which applies the
	// caller's grant: a withheld project is refused with 403 and nothing about
	// it is returned. It runs even when this handler has no project dir (a PG
	// backend), so no caller can probe an arbitrary path through the fallback.
	if h.switcher != nil && (h.projectDir == "" || !sameDir(abs, h.projectDir)) {
		dir, err := h.switcher(ctx, abs)
		if err == nil {
			_, statErr := os.Stat(filepath.Join(dir, ".leankg"))
			respondEnvelope(w, http.StatusOK, okEnvelope(map[string]any{
				"is_directory":   true,
				"has_database":   statErr == nil,
				"needs_indexing": false,
				"is_github":      false,
				"project_path":   dir,
				"project":        dir,
				"element_count":  nil,
				// Subsequent calls must select the project explicitly.
				"select_with_project_param": true,
			}))
			return
		}
		if httpx.CodeOf(err) == errs.PermissionDenied.Code {
			httpx.WriteError(w, err)
			return
		}
	}
	// Existence is checked after the grant, so a restricted caller gets the same
	// refusal for a missing directory as for one it is not granted.
	if st, err := os.Stat(abs); err != nil || !st.IsDir() {
		respondEnvelope(w, http.StatusNotFound, failEnvelope("Directory not found. Please check the path and try again."))
		return
	}
	// Without a switcher, a different root is refused with the accurate fix
	// rather than a claim that switching is impossible.
	if h.projectDir != "" && !sameDir(abs, h.projectDir) {
		respondEnvelope(w, http.StatusBadRequest, failEnvelope(fmt.Sprintf(
			"this listener serves %s; to serve several projects start it with LEANKG_PROJECT_DIRS=<dir>[,<dir>...] and select one per request with ?project=<dir|name>",
			h.projectDir)))
		return
	}
	els, err := h.engine.ElementCount(ctx)
	var count *int
	if err == nil {
		count = &els
	}
	_, statErr := os.Stat(filepath.Join(abs, ".leankg"))
	data := map[string]any{
		"is_directory":   true,
		"has_database":   statErr == nil,
		"needs_indexing": false,
		"is_github":      false,
		"project_path":   abs,
		"element_count":  count,
	}
	respondEnvelope(w, http.StatusOK, okEnvelope(data))
}

func sameDir(a, b string) bool {
	return filepath.Clean(a) == filepath.Clean(b)
}
