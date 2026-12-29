package auto

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/FreePeak/LeanKG/internal/auth"
	"github.com/FreePeak/LeanKG/internal/core"
	"github.com/FreePeak/LeanKG/internal/embed"
	"github.com/FreePeak/LeanKG/internal/errs"
	"github.com/FreePeak/LeanKG/internal/flock"
	"github.com/FreePeak/LeanKG/internal/httpx"
	"github.com/FreePeak/LeanKG/internal/langs"
	"github.com/FreePeak/LeanKG/internal/refresh"
)

// AutoConfigRequest controls the MCP auto-init behaviors served over REST.
// POST /api/v1/mcp/auto-config — no project parameter; always operates on
// the served project's own engine (the default project when no router is set).
type AutoConfigRequest struct {
	IndexEnabled      bool `json:"index_enabled"`
	EmbedEnabled      bool `json:"embed_enabled"`
	EmbedDebounceSecs int  `json:"embed_debounce_seconds,omitempty"`
	// CWD is the caller's working directory (FR-ZCP-01 clause 3). The route
	// used to ignore it entirely and index engine.ProjectDir() — measured on a
	// 298-project host, an agent working in one repo could only ever index the
	// project the server happened to serve, and the response said nothing
	// either way. It is resolved against the served project: when the cwd is
	// inside it (or IS it) the served project is used; when it is not, the
	// caller is told rather than silently indexing a project they are not in.
	CWD string `json:"cwd"`
}

var (
	autoIndexMu      sync.Mutex
	autoIndexRunning bool
	autoEmbedMu      sync.Mutex
	autoEmbedRunning bool
)

func decodeJSON[T any](w http.ResponseWriter, r *http.Request, into *T) bool {
	w.Header().Set("Content-Type", "application/json")
	if err := httpx.DecodeJSON(w, r, into); err != nil {
		httpx.WriteError(w, err)
		return false
	}
	return true
}

// Router is the per-request project selector (internal/projects). It is an
// interface so this package does not import the concrete router.
type Router interface {
	EngineFor(ctx context.Context, project string) (*core.Engine, func(), error)
	MultiProject() bool
}

// Option configures RegisterAutoConfig.
type Option func(*config)

type config struct {
	router      Router
	jobs        *Jobs
	embedStart  func(context.Context) (embed.Provider, func(), error)
	embedPolicy refresh.EmbedPolicy
}

// run starts fn on the jobs' server-lifetime context. Without a wired Jobs it
// runs on a copy of the request context that is not cancelled when the
// handler returns (values are kept, cancellation is not). Such a job is not
// stopped on shutdown, so serve must wire a Jobs for that.
func (c config) run(r *http.Request, fn func(context.Context)) {
	if c.jobs != nil {
		c.jobs.Go(fn)
		return
	}
	go fn(context.WithoutCancel(r.Context()))
}

// Jobs runs the background auto-config jobs. Its context is derived from the
// server's root context, so a job outlives the request that started it.
type Jobs struct {
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

// NewJobs derives the jobs' context from root, the server lifetime context.
func NewJobs(root context.Context) *Jobs {
	ctx, cancel := context.WithCancel(root)
	return &Jobs{ctx: ctx, cancel: cancel}
}

// Go runs fn in a goroutine tracked by Wait and Stop.
func (j *Jobs) Go(fn func(context.Context)) {
	j.wg.Add(1)
	go func() {
		defer j.wg.Done()
		fn(j.ctx)
	}()
}

// Wait blocks until every started job has returned.
func (j *Jobs) Wait() { j.wg.Wait() }

// Stop cancels the jobs' context and waits for them to return.
func (j *Jobs) Stop() {
	j.cancel()
	j.wg.Wait()
}

// WithRouter lets the endpoint honour ?project=<dir or name>, the same
// selector the query path uses.
//
// Without it the route wraps cmd's routeByProject, so its own mux matches the
// path first and EVERY request goes to the default engine — measured live:
// ?project=/another/repo still answered project=/…/freepeak/leankg. That made
// #490's 409 advice ("send ?project=…") false, which is worse than no advice.
// With it, the selector resolves before the engine is chosen.
func WithRouter(r Router) Option { return func(c *config) { c.router = r } }

// WithJobs runs the auto-config jobs on jobs. The serve command wires one
// Jobs with the server's root context and calls Stop on shutdown.
func WithJobs(j *Jobs) Option { return func(c *config) { c.jobs = j } }

// WithEmbedStart names how the auto-embed job resolves its provider (the serve
// command passes embed.Start over the configuration it read). Without it an
// auto-embed request is skipped with a reason.
func WithEmbedStart(start func(context.Context) (embed.Provider, func(), error), policy refresh.EmbedPolicy) Option {
	return func(c *config) { c.embedStart, c.embedPolicy = start, policy }
}

// RegisterAutoConfig mounts POST /api/v1/mcp/auto-config on the mux.
// The endpoint triggers background auto-index and/or auto-embed for the
// selected project; both default to off and must be explicitly enabled.
func RegisterAutoConfig(h http.Handler, engine *core.Engine, opts ...Option) http.Handler {
	var cfg config
	for _, o := range opts {
		o(&cfg)
	}
	mux := http.NewServeMux()
	mux.Handle("/", auth.Public(h)) // delegates; the REST or MCP mux declares its own roles
	mux.Handle("POST /api/v1/mcp/auto-config", auth.Require(auth.Contributor, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		eng := engine
		release := func() {}
		// With a router wired, every selector goes through it, the empty one
		// included, so the default project's grant is checked like any other.
		// Without one we keep the single-engine behaviour a stdio spawn depends on.
		if cfg.router != nil {
			resolved, rel, err := cfg.router.EngineFor(r.Context(), r.URL.Query().Get("project"))
			if err != nil {
				// Fail closed: an unknown selector never falls back to the
				// default engine, and nothing is indexed.
				if httpx.CodeOf(err) == errs.PermissionDenied.Code {
					httpx.WriteError(w, err)
					return
				}
				httpx.WriteMessage(w, http.StatusBadRequest, err.Error())
				return
			}
			eng, release = resolved, rel
		}
		// The project lease passes to the index job when one starts, since the
		// job outlives the request; otherwise the request releases it.
		if !handleAutoConfig(w, r, eng, cfg, release) {
			release()
		}
	})))
	return mux
}

// handleAutoConfig answers one auto-config request. release drops the
// project lease; it reports whether a job took that lease over.
func handleAutoConfig(w http.ResponseWriter, r *http.Request, engine *core.Engine, cfg config, release func()) (jobHoldsLease bool) {
	var req AutoConfigRequest
	if !decodeJSON(w, r, &req) {
		return false
	}
	if req.EmbedDebounceSecs == 0 {
		req.EmbedDebounceSecs = 120
	}

	projectDir := engine.ProjectDir()

	// FR-ZCP-01 clause 3: a caller asking to auto-index the project it is
	// working in must not silently index a different one. The routing layer
	// selects the engine from ?project= (cmd/leankg/multiproject.go), so the
	// engine this handler holds IS the selected project; a cwd outside it means
	// the caller is working somewhere else and would get the wrong reindex.
	// We refuse with the fix rather than acting on a project they are not in
	// — the same fail-closed rule #480 applied to the query path.
	if req.CWD != "" && !withinDir(projectDir, req.CWD) && !withinDir(req.CWD, projectDir) {
		httpx.WriteJSON(w, http.StatusConflict, map[string]any{
			"error":   "cwd is not inside the project this endpoint serves",
			"cwd":     req.CWD,
			"project": projectDir,
			"fix":     "send the same ?project=<dir or name> on the request URL that you would send on a query, or run leankg index in that directory",
		})
		return false
	}
	// Jobs start only after the refusal above, so a refused request starts none.
	// Both use the engine's store, so the last to end drops the project lease.
	left := new(atomic.Int32)
	done := func() {
		if left.Add(-1) == 0 {
			release()
		}
	}
	for _, on := range []bool{req.IndexEnabled, req.EmbedEnabled} {
		if on {
			left.Add(1)
			jobHoldsLease = true
		}
	}
	if req.IndexEnabled {
		cfg.run(r, func(ctx context.Context) {
			defer done()
			startAutoIndex(ctx, engine, projectDir)
		})
	}
	if req.EmbedEnabled {
		cfg.run(r, func(ctx context.Context) {
			defer done()
			startAutoEmbed(ctx, projectDir, req.EmbedDebounceSecs, cfg.embedStart, cfg.embedPolicy, engine.ForRefresh)
		})
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"index_enabled":          req.IndexEnabled,
		"embed_enabled":          req.EmbedEnabled,
		"embed_debounce_seconds": req.EmbedDebounceSecs,
		"project":                projectDir,
	})
	return jobHoldsLease
}

// startAutoIndex runs the index in a background goroutine (single-flight per
// process: a second call while one is in flight is a no-op with a logged note).
func startAutoIndex(ctx context.Context, engine *core.Engine, dir string) {
	autoIndexMu.Lock()
	if autoIndexRunning {
		autoIndexMu.Unlock()
		log.Printf("auto-config: index already running, skipping")
		return
	}
	autoIndexRunning = true
	autoIndexMu.Unlock()
	defer func() {
		autoIndexMu.Lock()
		autoIndexRunning = false
		autoIndexMu.Unlock()
	}()

	if _, err := os.Stat(filepath.Join(dir, ".leankg")); err != nil {
		log.Printf("auto-config: index skipped: no .leankg at %s", dir)
		return
	}
	langReg := langs.DefaultRegistry()
	if _, aerr := langReg.Activate(ctx, dir); aerr != nil {
		log.Printf("auto-config: index language detection: %v", aerr)
		return
	}
	res, err := engine.IndexDir(ctx, dir, langReg)
	if errors.Is(err, flock.ErrHeld) {
		log.Printf("auto-config: index skipped: another index of this store is running")
		return
	}
	if err != nil {
		log.Printf("auto-config: index failed: %v", err)
		return
	}
	if ierr := engine.RefreshInventory(ctx); ierr != nil {
		log.Printf("auto-config: index inventory refresh: %v", ierr)
	}
	log.Printf("auto-config: index complete: files=%d elements=%d relationships=%d", res.Files, res.Elements, res.Relationships)
}

// embedDebounce holds the embed job for its debounce window and reports false
// when the job's context ended first. Tests replace it to drive the window by
// channel instead of by the clock.
var embedDebounce = func(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

// startAutoEmbed waits the debounce window for index to settle, then runs
// the embedding pipeline in a background goroutine (single-flight per process).
func startAutoEmbed(ctx context.Context, dir string, debounceSecs int,
	start func(context.Context) (embed.Provider, func(), error), policy refresh.EmbedPolicy, onto func(refresh.Options) refresh.Options) {
	autoEmbedMu.Lock()
	if autoEmbedRunning {
		autoEmbedMu.Unlock()
		log.Printf("auto-config: embed already running, skipping")
		return
	}
	autoEmbedRunning = true
	autoEmbedMu.Unlock()
	defer func() {
		autoEmbedMu.Lock()
		autoEmbedRunning = false
		autoEmbedMu.Unlock()
	}()

	if !embedDebounce(ctx, time.Duration(debounceSecs)*time.Second) {
		return
	}

	if start == nil {
		log.Printf("auto-config: embed skipped: no embedding provider configured")
		return
	}
	// refresh starts the provider, so its policy can decide not to.
	opts := refresh.Options{Project: dir, Path: dir, Start: start, Policy: policy}
	if onto != nil {
		opts = onto(opts)
	}
	res, err := refresh.Run(ctx, opts)
	if err != nil {
		log.Printf("auto-config: embed failed: %v", err)
		return
	}
	if res.EmbedSkipped != "" {
		log.Printf("auto-config: embed skipped: %s", res.EmbedSkipped)
	} else {
		log.Printf("auto-config: embed complete: embedded=%d skipped=%d failed=%d", res.Embed.Embedded, res.Embed.Skipped, res.Embed.Failed)
	}
}

// withinDir reports whether path is dir itself or lives underneath it. Both
// are canonicalized first, so a symlinked or relative cwd still resolves.
func withinDir(dir, path string) bool {
	if dir == "" || path == "" {
		return false
	}
	d, err1 := filepath.Abs(dir)
	p, err2 := filepath.Abs(path)
	if err1 != nil || err2 != nil {
		return false
	}
	if d == p {
		return true
	}
	return strings.HasPrefix(p, d+string(filepath.Separator))
}
