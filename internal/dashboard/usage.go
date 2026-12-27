package dashboard

// The usage routes of the one dashboard. They share one window, one client and
// one project filter, so counts agree from page to page.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"log"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/FreePeak/LeanKG/internal/core"
	"github.com/FreePeak/LeanKG/internal/httpx"
	"github.com/FreePeak/LeanKG/internal/servebind"
	"github.com/FreePeak/LeanKG/internal/telemetry"
	"github.com/FreePeak/LeanKG/internal/telemetry/metrics"
)

const defaultDays = 30

// Code is the read-only view of one project's index; *core.Engine is one.
type Code interface {
	ProjectDir() string
	Status(ctx context.Context) (map[string]any, error)
	QueryAnswer(ctx context.Context, req core.QueryRequest) (core.Answer, error)
	GraphElements(ctx context.Context) ([]core.Element, error)
}

type projectIndex struct {
	State        string     `json:"state"` // fresh | stale | not_indexed | unknown
	IndexedAt    *time.Time `json:"indexed_at"`
	FilesChanged *int       `json:"files_changed"`
}

type project struct {
	ID        string       `json:"id"`
	Name      string       `json:"name"`
	PathLabel string       `json:"path_label"`
	Index     projectIndex `json:"index"`
	LocalRoot string       `json:"local_root,omitempty"` // to this machine only
	path      string
	served    bool
	Lookups   int `json:"lookups"` // recorded, of any age
}

type capabilities struct {
	Recording   string          `json:"recording"`
	Transcripts map[string]bool `json:"transcripts"`
	Code        bool            `json:"code"`
	Knowledge   bool            `json:"knowledge"`
	Projects    []project       `json:"projects"`
}

func (s *Server) pathLabel(p string) string {
	if h := s.opts.UserHome; h != "" && strings.HasPrefix(p, h+string(filepath.Separator)) {
		return "~" + strings.TrimPrefix(p, h)
	}
	return p
}

// projects are the served projects followed by those only the ledger knows.
// The id is the directory name, with a path hash when two share it.
func (s *Server) projects(ctx context.Context, st telemetry.Store) ([]project, error) {
	served := []string{}
	if s.opts.Dirs != nil {
		served = s.opts.Dirs()
	}
	calls, err := st.Calls(ctx, telemetry.CallFilter{})
	if err != nil {
		return nil, err
	}
	// A project only the ledger knows is listed once something was looked up.
	lookups := map[string]int{}
	for _, c := range calls {
		if c.Project != "" && metrics.IsLookup(c) {
			lookups[c.Project]++
		}
	}
	seen := map[string]bool{}
	for p := range lookups {
		if !slices.Contains(served, p) {
			seen[p] = true
		}
	}
	names := map[string]int{}
	all := append(slices.Clone(served), slices.Sorted(maps.Keys(seen))...)
	for _, p := range all {
		names[metrics.ProjectName(p)]++
	}
	out := make([]project, 0, len(all))
	for i, p := range all {
		name := metrics.ProjectName(p)
		id := name
		if names[name] > 1 {
			sum := sha256.Sum256([]byte(p))
			id = name + "~" + hex.EncodeToString(sum[:4])
		}
		out = append(out, project{ID: id, Name: name, PathLabel: s.pathLabel(p), Index: projectIndex{State: "unknown"}, Lookups: lookups[p], path: p, served: i < len(served)})
	}
	return out, nil
}

// index reads the state of one served project; a project that cannot be opened
// stays unknown.
func (s *Server) index(ctx context.Context, dir string) projectIndex {
	out := projectIndex{State: "unknown"}
	if s.opts.Open == nil {
		return out
	}
	code, release, err := s.opts.Open(ctx, dir)
	if err != nil {
		log.Printf("dashboard: open project: %v", err)
		return out
	}
	defer release()
	status, err := code.Status(ctx)
	if err != nil {
		log.Printf("dashboard: project status: %v", err)
		return out
	}
	if n, ok := status["elements"].(int); ok && n == 0 {
		out.State = "not_indexed"
		return out
	}
	out.State = "stale"
	if status["freshness"] == "fresh" {
		out.State = "fresh"
	}
	if wm, ok := status["watermark"].(map[string]any); ok {
		if at, ok := wm["at"].(int64); ok && at > 0 {
			t := time.Unix(at, 0).UTC()
			out.IndexedAt = &t
		}
	}
	return out
}

// view parses days, client and project. It writes the error response and
// returns false on failure.
func (s *Server) view(w http.ResponseWriter, r *http.Request) (reqCtx, metrics.View, bool) {
	var none metrics.View
	cfg, err := s.config()
	if err != nil {
		log.Printf("dashboard: telemetry config: %v", err)
		httpx.WriteMessage(w, http.StatusInternalServerError, "telemetry config unreadable")
		return reqCtx{}, none, false
	}
	st, err := s.led.store(r.Context())
	if err != nil {
		log.Printf("dashboard: telemetry ledger: %v", err)
		httpx.WriteMessage(w, http.StatusInternalServerError, "telemetry ledger unavailable")
		return reqCtx{}, none, false
	}
	q := r.URL.Query()
	now := s.opts.Now()
	since := metrics.WindowStart(defaultDays, now)
	switch v := q.Get("days"); v {
	case "":
		if !s.opts.Since.IsZero() {
			since = s.opts.Since
		}
	case "7", "30", "90":
		n, _ := strconv.Atoi(v)
		since = metrics.WindowStart(n, now)
	default:
		httpx.WriteMessage(w, http.StatusBadRequest, "days must be 7, 30 or 90")
		return reqCtx{}, none, false
	}
	path := s.opts.Project
	if id := q.Get("project"); id != "" {
		all, err := s.projects(r.Context(), st)
		if err != nil {
			s.respond(w, nil, err)
			return reqCtx{}, none, false
		}
		i := slices.IndexFunc(all, func(p project) bool { return p.ID == id })
		if i < 0 {
			httpx.WriteMessage(w, http.StatusNotFound, "unknown project")
			return reqCtx{}, none, false
		}
		path = all[i].path
	}
	v := metrics.View{Level: telemetry.EffectiveLevel(cfg, os.Getenv("LEANKG_TELEMETRY")), Since: since, Client: q.Get("client"), Project: path, Now: now,
		Granted:  func(client string) bool { return telemetry.SessionsGranted(cfg, client) },
		Compared: s.comparedSnapshot(),
	}
	return reqCtx{st: st, cfg: cfg, opts: metrics.Options{Since: since, Client: v.Client, Project: path, Now: s.opts.Now}}, v, true
}

func (s *Server) comparedSnapshot() map[string]bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return maps.Clone(s.compared)
}

func (s *Server) capabilities(w http.ResponseWriter, r *http.Request) {
	rc, _, ok := s.view(w, r)
	if !ok {
		return
	}
	all, err := s.projects(r.Context(), rc.st)
	if err != nil {
		s.respond(w, nil, err)
		return
	}
	out := capabilities{
		Recording:   string(telemetry.EffectiveLevel(rc.cfg, os.Getenv("LEANKG_TELEMETRY"))),
		Transcripts: map[string]bool{},
		Knowledge:   s.opts.Harness != nil,
		Projects:    all,
	}
	for _, a := range s.opts.Adapters {
		out.Transcripts[a.Client()] = telemetry.SessionsGranted(rc.cfg, a.Client())
	}
	local := localRequest(r)
	for i := range out.Projects {
		if local {
			out.Projects[i].LocalRoot = out.Projects[i].path
		}
		if out.Projects[i].served {
			out.Code = s.opts.Open != nil
			out.Projects[i].Index = s.index(r.Context(), out.Projects[i].path)
		}
	}
	respondJSON(w, http.StatusOK, out)
}

func (s *Server) overview(w http.ResponseWriter, r *http.Request) {
	rc, v, ok := s.view(w, r)
	if !ok {
		return
	}
	out, err := metrics.Totals(r.Context(), rc.st, v)
	if err == nil {
		err = s.stateMetrics(r.Context(), rc, v.Level, &out)
	}
	s.respond(w, out, err)
}

func (s *Server) failures(w http.ResponseWriter, r *http.Request) {
	rc, v, ok := s.view(w, r)
	if !ok {
		return
	}
	out, err := metrics.Causes(r.Context(), rc.st, v)
	s.respond(w, out, err)
}

func (s *Server) sessions(w http.ResponseWriter, r *http.Request) {
	rc, v, ok := s.view(w, r)
	if !ok {
		return
	}
	limit := 50
	if l := r.URL.Query().Get("limit"); l != "" {
		n, err := strconv.Atoi(l)
		if err != nil || n < 1 || n > 500 {
			httpx.WriteMessage(w, http.StatusBadRequest, "limit must be between 1 and 500")
			return
		}
		limit = n
	}
	day := r.URL.Query().Get("day")
	if _, err := time.Parse(time.DateOnly, day); day != "" && err != nil {
		httpx.WriteMessage(w, http.StatusBadRequest, "day must be YYYY-MM-DD")
		return
	}
	out, err := metrics.Cards(r.Context(), rc.st, v, day, r.URL.Query().Get("cursor"), limit)
	s.respond(w, out, err)
}

func (s *Server) session(w http.ResponseWriter, r *http.Request) {
	rc, v, ok := s.view(w, r)
	if !ok {
		return
	}
	out, found, err := metrics.Page(r.Context(), rc.st, v, r.PathValue("id"))
	if err == nil && !found {
		httpx.WriteMessage(w, http.StatusNotFound, "session not found")
		return
	}
	s.respond(w, out, err)
}

// localRequest reports whether r comes from this machine with no proxy between,
// so that a local path means something to the reader.
func localRequest(r *http.Request) bool {
	return r.Header.Get("X-Forwarded-For") == "" && r.Header.Get("Forwarded") == "" &&
		servebind.IsLoopback(r.RemoteAddr) && servebind.IsLoopback(r.Host)
}
