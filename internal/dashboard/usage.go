package dashboard

// The usage routes of the one dashboard. They share one window, one client and
// one project filter, so counts agree from page to page.

import (
	"cmp"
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
	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/pathguard"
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
	State        string     `json:"state"` // fresh | stale | incomplete | not_indexed | unknown
	IndexedAt    *time.Time `json:"indexed_at"`
	FilesChanged *int       `json:"files_changed"`
	// Reason says why a stale index is stale when no changed file does.
	Reason string `json:"reason,omitempty"`
}

type project struct {
	ID        string       `json:"id"`
	Name      string       `json:"name"`
	PathLabel string       `json:"path_label"`
	Index     projectIndex `json:"index"`
	LocalRoot string       `json:"local_root,omitempty"` // to this machine only
	path      string
	dir       string   // canonical; path is what the ledger filters on
	paths     []string // every project path the ledger holds that lies in dir
	Lookups   int      `json:"lookups"` // recorded, of any age
}

type capabilities struct {
	Recording   string          `json:"recording"`
	Transcripts map[string]bool `json:"transcripts"`
	Code        bool            `json:"code"`
	Knowledge   bool            `json:"knowledge"`
	Projects    []project       `json:"projects"`
	Folders     []folder        `json:"folders"`  // hold several of Projects
	Filtered    bool            `json:"filtered"` // --project limits the figures when none is chosen
}

func (s *Server) pathLabel(p string) string {
	if h := s.opts.UserHome; h != "" && strings.HasPrefix(p, h+string(filepath.Separator)) {
		return "~" + strings.TrimPrefix(p, h)
	}
	return p
}

// projects are the projects with an index among the served ones and, with Add,
// the known ones and those the ledger recorded look-ups in. The id is the directory name,
// with a path hash when two share it.
func (s *Server) projects(ctx context.Context, st telemetry.Store) ([]project, error) {
	calls, err := st.Calls(ctx, telemetry.CallFilter{})
	if err != nil {
		return nil, err
	}
	lookups, recorded := map[string]int{}, map[string]string{}
	spelled := map[string]string{} // recorded project path -> canonical dir
	for _, c := range calls {
		if c.Project == "" {
			continue
		}
		dir, ok := spelled[c.Project]
		if !ok {
			dir = index.CanonicalRoot(telemetry.ExpandHome(c.Project))
			spelled[c.Project] = dir
		}
		if metrics.IsLookup(c) {
			lookups[dir]++
			recorded[dir] = c.Project
		}
	}
	var candidates []string
	if s.opts.Dirs != nil {
		candidates = s.opts.Dirs()
	}
	if s.opts.Add != nil {
		if s.opts.Known != nil {
			candidates = append(candidates, s.opts.Known(ctx)...)
		}
		candidates = append(candidates, slices.Sorted(maps.Keys(recorded))...)
	}
	has, done := s.probe()
	defer done()
	seen, names := map[string]bool{}, map[string]int{}
	out := []project{}
	for _, c := range candidates {
		dir := index.CanonicalRoot(c)
		if seen[dir] {
			continue
		}
		seen[dir] = true
		if info, err := os.Stat(dir); err != nil || !info.IsDir() || !has(ctx, dir) || s.opts.Add != nil && !s.opts.Add(ctx, dir) {
			continue
		}
		p := project{Name: metrics.ProjectName(dir), PathLabel: s.pathLabel(dir), Index: projectIndex{State: "unknown"}, Lookups: lookups[dir], path: cmp.Or(recorded[dir], dir), dir: dir}
		for path, in := range spelled {
			if pathguard.Within(in, dir) {
				p.paths = append(p.paths, path)
			}
		}
		names[p.Name]++
		out = append(out, p)
	}
	for i, p := range out {
		out[i].ID = p.Name
		if names[p.Name] > 1 {
			sum := sha256.Sum256([]byte(p.dir))
			out[i].ID = p.Name + "~" + hex.EncodeToString(sum[:4])
		}
	}
	return out, nil
}

// probe opens one round of index questions; without one no folder has an index.
func (s *Server) probe() (func(context.Context, string) bool, func()) {
	if s.opts.Probe == nil {
		return func(context.Context, string) bool { return false }, func() {}
	}
	return s.opts.Probe()
}

// states is the index state of each of ps: read from their stores when States
// is set, else by opening each.
func (s *Server) states(ctx context.Context, ps []project) func(dir string) projectIndex {
	if s.opts.States == nil {
		return func(dir string) projectIndex { return s.index(ctx, dir) }
	}
	dirs := make([]string, len(ps))
	for i, p := range ps {
		dirs[i] = p.dir
	}
	all := s.opts.States(ctx, dirs)
	return func(dir string) projectIndex {
		status, ok := all[dir]
		if !ok {
			return projectIndex{State: "unknown"}
		}
		incomplete, _ := status["incomplete"].(bool)
		return indexOf(status, incomplete)
	}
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
	// Said before anything else: a stopped rebuild holds no elements either.
	incomplete := false
	if c, ok := code.(interface {
		IndexIncomplete(context.Context) (bool, error)
	}); ok {
		incomplete, err = c.IndexIncomplete(ctx)
		if err != nil {
			log.Printf("dashboard: project status: %v", err)
			return out
		}
	}
	return indexOf(status, incomplete)
}

// indexOf reads a status answer.
func indexOf(status map[string]any, incomplete bool) projectIndex {
	out := projectIndex{State: "unknown"}
	if n, ok := status["elements"].(int); ok && n == 0 && !incomplete {
		out.State = "not_indexed"
		return out
	}
	out.State = "stale"
	if status["freshness"] == "fresh" {
		out.State = "fresh"
	}
	if why, ok := status["index_outdated"].(string); ok {
		out.State, out.Reason = "stale", why
	}
	if incomplete {
		out.State = "incomplete"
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
	var chosen map[string]bool
	var all []project
	if id := q.Get("project"); id != "" {
		var err error
		if all, err = s.projects(r.Context(), st); err != nil {
			s.respond(w, nil, err)
			return reqCtx{}, none, false
		}
		named := s.named(all, id)
		if len(named) == 0 {
			httpx.WriteMessage(w, http.StatusNotFound, "unknown project")
			return reqCtx{}, none, false
		}
		chosen = map[string]bool{}
		for _, p := range named {
			chosen[p.dir] = true
		}
		if named[0].ID == id {
			path = named[0].path
		} else {
			// A folder: the ledger itself is narrowed to its repositories.
			path, st = "", newFolderStore(st, named)
		}
	}
	kind := q.Get("kind")
	switch kind {
	case "", "all":
		kind = ""
	case metrics.KindAgents, metrics.KindScripts:
	default:
		httpx.WriteMessage(w, http.StatusBadRequest, "kind is agents, scripts or all")
		return reqCtx{}, none, false
	}
	v := metrics.View{Kind: kind, Level: telemetry.EffectiveLevel(cfg, os.Getenv("LEANKG_TELEMETRY")), Since: since, Client: q.Get("client"), Project: path, Now: now,
		Granted: func(client string) bool { return telemetry.SessionsGranted(cfg, client) },
	}
	return reqCtx{st: st, cfg: cfg, chosen: chosen, projects: all, opts: metrics.Options{Since: since, Client: v.Client, Project: path, Now: s.opts.Now}}, v, true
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
		Filtered:    s.opts.Project != "",
		Folders:     s.folders(all),
	}
	for _, a := range s.opts.Adapters {
		out.Transcripts[a.Client()] = telemetry.SessionsGranted(rc.cfg, a.Client())
	}
	local := localRequest(r)
	state := s.states(r.Context(), out.Projects)
	for i := range out.Projects {
		if local {
			out.Projects[i].LocalRoot = out.Projects[i].dir
		}
		out.Code = true
		out.Projects[i].Index = state(out.Projects[i].dir)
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
	s.report(w, rc, out, err)
}

func (s *Server) failures(w http.ResponseWriter, r *http.Request) {
	rc, v, ok := s.view(w, r)
	if !ok {
		return
	}
	out, err := metrics.Causes(r.Context(), rc.st, v)
	s.report(w, rc, out, err)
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
	s.report(w, rc, out, err)
}

func (s *Server) session(w http.ResponseWriter, r *http.Request) {
	rc, v, ok := s.view(w, r)
	if !ok {
		return
	}
	v.NoCompare = func(c telemetry.CallEvent) string {
		_, why := s.cannotCompare(c)
		return why
	}
	out, found, err := metrics.Page(r.Context(), rc.st, v, r.PathValue("id"))
	if err == nil && !found {
		httpx.WriteMessage(w, http.StatusNotFound, "session not found")
		return
	}
	s.report(w, rc, out, err)
}

// localRequest reports whether r comes from this machine with no proxy between,
// so that a local path means something to the reader.
func localRequest(r *http.Request) bool {
	return r.Header.Get("X-Forwarded-For") == "" && r.Header.Get("Forwarded") == "" &&
		servebind.IsLoopback(r.RemoteAddr) && servebind.IsLoopback(r.Host)
}
