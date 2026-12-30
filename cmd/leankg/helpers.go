package main

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/FreePeak/LeanKG/cmd/internal/embedenv"
	"github.com/FreePeak/LeanKG/internal/auth"
	"github.com/FreePeak/LeanKG/internal/cliargs"
	"github.com/FreePeak/LeanKG/internal/core"
	"github.com/FreePeak/LeanKG/internal/embed"
	"github.com/FreePeak/LeanKG/internal/errs"
	"github.com/FreePeak/LeanKG/internal/httpx"
	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/langs"
	"github.com/FreePeak/LeanKG/internal/portfolioreg"
	"github.com/FreePeak/LeanKG/internal/projectcfg"
	"github.com/FreePeak/LeanKG/internal/refresh"
	"github.com/FreePeak/LeanKG/internal/rest"
	"github.com/FreePeak/LeanKG/internal/setupcfg"
	"github.com/FreePeak/LeanKG/internal/sources"
	"github.com/FreePeak/LeanKG/internal/store"
	"github.com/FreePeak/LeanKG/internal/summarize"
	"github.com/FreePeak/LeanKG/internal/webhook"
)

// httpMux wraps the MCP handler with a /health endpoint for supervision.
func httpMux(mcp http.Handler) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /health", auth.Public(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	})))
	mux.Handle("/mcp", auth.Public(mcp)) // the MCP handler authorises each tool itself
	return mux
}

// gateAutoConfig puts the auto-config route behind the REST auth middleware on
// the MCP listener and sends every other path to mcp. autoConfig is the handler
// restauto.RegisterAutoConfig returns (it mounts the route and sends the rest
// to mcp). The MCP handler authorises each tool itself, so the other paths
// stay open to an anonymous handshake while the gate is on.
func gateAutoConfig(st store.Backend, mcp, autoConfig http.Handler) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/api/v1/mcp/auto-config", auth.Public(auth.MiddlewareWithStore(st, refuseOrgScoped(st, autoConfig))))
	mux.Handle("/", auth.Public(mcp))
	return mux
}

// restRoot mounts the REST listener's routes around its gated handler. The
// auth bootstrap is public by design (its handlers enforce their own checks).
// The git webhook is public to the gate because a git host cannot send a
// bearer token: internal/webhook authenticates every call with its own secret
// and answers 404 while none is set.
// On a hosted listener /health answers ahead of the gate, so an orchestrator
// probe needs no token, and the project registry is mounted with its own Admin
// check. Everything else sits behind the bearer gate.
func restRoot(st auth.Store, hosted bool, projectAdmin, gitHook, api http.Handler) http.Handler {
	root := http.NewServeMux()
	root.Handle("/api/v1/auth/", auth.Public(auth.Routes(st)))
	root.Handle("POST "+webhook.Path, auth.Public(gitHook))
	if hosted {
		root.Handle("GET /health", auth.Public(rest.HealthHandler()))
		root.Handle("/api/v1/projects", auth.Public(projectAdmin))
	}
	root.Handle("/", auth.Public(auth.MiddlewareWithStore(st, api)))
	return root
}

// refuseOrgScoped answers 403 to a caller whose token carries an org. The
// auto-config route picks its project without the org scope, so an org-keyed
// token must not reach it; the project's own routes are scoped instead.
func refuseOrgScoped(st auth.Store, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		scope, err := auth.RequestScope(r.Context(), st, r)
		if err != nil {
			httpx.WriteError(w, errs.NewError(errs.Unauthorized, errs.Unauthorized.Cause, ""))
			return
		}
		if scope != nil {
			httpx.WriteError(w, errs.NewError(errs.PermissionDenied,
				"auto-config is not available to an org-scoped token", ""))
			return
		}
		next.ServeHTTP(w, r)
	})
}

// shutdownTimeout bounds how long a listener may drain in-flight requests once
// serve is asked to stop. Past it the listener is closed by force.
const shutdownTimeout = 5 * time.Second

// joinFleet waits for a maintenance loop (maintain.Run or RunFleet) to exit
// after its context is cancelled. The loop is ctx-aware, so it returns within
// one unit of work. A loop still running after budget is logged and abandoned,
// so a stuck pass cannot hold shutdown forever. It reports whether the loop
// exited within the budget.
func joinFleet(done <-chan struct{}, budget time.Duration) bool {
	select {
	case <-done:
		return true
	case <-time.After(budget):
		log.Printf("maintenance: fleet did not stop within %s, shutting down anyway", budget)
		return false
	}
}

// endpoint is one listen address and the handler that serves it.
type endpoint struct {
	addr string
	h    http.Handler
	// open reports whether the server gates nobody (see openGate). Nil is a
	// listener with no gate at all.
	open func(context.Context) bool
	// bodyTimeout overrides the default bodyTimeout; tests shorten it.
	bodyTimeout time.Duration
}

// bodyTimeout is how long an unauthenticated request body may take to arrive.
const bodyTimeout = 30 * time.Second

// openGate reports whether st authenticates no caller. An unknown state counts
// as open, the stricter side for the browser guard.
func openGate(st auth.Store) func(context.Context) bool {
	return func(ctx context.Context) bool {
		gated, err := auth.GateEnabled(ctx, st)
		return err != nil || !gated
	}
}

// listener is a bound socket and the server that serves it.
type listener struct {
	ln  net.Listener
	srv *http.Server
}

// bindAll binds every endpoint before anything serves, so a port that is
// already in use is reported before a request is accepted. Every listener is
// wrapped in the guards its requests need before a route sees them. When one bind
// fails, the listeners bound so far are closed and the error is returned.
func bindAll(eps ...endpoint) ([]listener, error) {
	ls := make([]listener, 0, len(eps))
	for _, ep := range eps {
		ln, err := net.Listen("tcp", ep.addr)
		if err != nil {
			for _, l := range ls {
				_ = l.ln.Close()
			}
			return nil, fmt.Errorf("bind %s: %w", ep.addr, err)
		}
		ls = append(ls, listener{ln: ln, srv: &http.Server{
			Handler:           httpx.BodyDeadline(cmp.Or(ep.bodyTimeout, bodyTimeout), httpx.BrowserGuard(ep.open, webhook.Path, ep.h)),
			ReadHeaderTimeout: 5 * time.Second,
		}})
	}
	return ls, nil
}

// runServers serves every listener until ctx is cancelled or one of them fails.
// A Serve error other than http.ErrServerClosed cancels the rest and is
// returned. On cancellation each server is shut down gracefully, within
// shutdownTimeout, and runServers returns only after every Shutdown has
// finished, so the caller may close its stores once it returns.
func runServers(ctx context.Context, ls ...listener) error {
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		<-gctx.Done()
		sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
		defer cancel()
		for _, l := range ls {
			if err := l.srv.Shutdown(sctx); err != nil {
				log.Printf("serve: %s did not drain within %s, closing it: %v", l.ln.Addr(), shutdownTimeout, err)
				_ = l.srv.Close()
			}
		}
		return nil
	})
	for _, l := range ls {
		g.Go(func() error {
			if err := l.srv.Serve(l.ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
				return fmt.Errorf("listener %s stopped: %w", l.ln.Addr(), err)
			}
			return nil
		})
	}
	return g.Wait()
}

// resolveProjectDir picks the project directory for a verb: the explicit
// --project/--path value, then LEANKG_PROJECT, then the working directory,
// then the leankg.yaml project.project_path / project.root anchor
// (canonicalized before use — Rust MCPServer::resolve_project_root, N3).
func resolveProjectDir(flagValue string) string {
	dir := flagValue
	if dir == "" {
		dir = envOr("LEANKG_PROJECT", ".")
	}
	if dbDir := filepath.Join(dir, ".leankg"); projectcfg.ResolveProjectDBDir(dbDir) != dbDir {
		dir = filepath.Dir(projectcfg.ResolveProjectRoot(dbDir))
	}
	return dir
}

// openEngine opens a project's store and returns a query-ready engine with the
// project directory and the lazily-activated language registry wired, exactly
// like the serving transports. The caller closes the returned store.
func openEngine(ctx context.Context, dir string, mode store.Mode) (*core.Engine, store.Backend, error) {
	st, err := openStore(ctx, dir, "", mode)
	if err != nil {
		return nil, nil, err
	}
	// Query-time embedding for one-shot verbs: attach only (embed.Attach never
	// spawns), so a CLI run can never orphan a sidecar. Without this,
	// `leankg query --action semantic` could never reach L3 even with a
	// provider running — found dogfooding the real repo.
	var embedder embed.Provider
	if cfg, cerr := embedConfigFromEnv(); embedenv.Asked(cfg, false) && !queryEmbedOff(dir) {
		if cerr == nil {
			p, _, perr := embed.Attach(cfg)
			if cerr = perr; perr == nil {
				embedder = p
			}
		}
		if cerr != nil {
			fmt.Fprintf(os.Stderr, "embed provider: %v (L3 degraded)\n", cerr)
		}
	}
	var langReg *langs.Registry
	reg := langs.DefaultRegistry()
	if _, aerr := reg.Activate(ctx, dir); aerr == nil {
		langReg = reg
	}
	return core.New(st, core.Options{Embedder: embedder, ProjectDir: dir, Langs: langReg, Fields: childFields}), st, nil
}

// hookMaxFilesDefault is the indexable-file count above which the SessionStart
// hook leaves a git repo to a manual index.
const hookMaxFilesDefault = 10000

// hookMaxEmbedDefault is the embed backlog (elements that need vectors) above
// which the SessionStart hook leaves the embed to a manual run.
const hookMaxEmbedDefault = 500

// hookLimit is the named env var when it parses as a positive integer, else def.
func hookLimit(env string, def int) int {
	if n, err := strconv.Atoi(os.Getenv(env)); err == nil && n > 0 {
		return n
	}
	return def
}

// hookBudgetDefault is the time budget of one index --hook run (plan D5).
const hookBudgetDefault = 10 * time.Second

// hookBudget is the time budget of one index --hook run: the --hook-budget flag
// when set, else LEANKG_HOOK_BUDGET when it parses as a positive duration, else
// hookBudgetDefault.
func hookBudget(flagValue time.Duration) time.Duration {
	if flagValue > 0 {
		return flagValue
	}
	if d, err := time.ParseDuration(os.Getenv("LEANKG_HOOK_BUDGET")); err == nil && d > 0 {
		return d
	}
	return hookBudgetDefault
}

// hookBigRepoSkip is the hook's size gate. A git repo root whose HEAD holds more
// indexable files than LEANKG_HOOK_MAX_FILES is left for a manual run, and so is a repo
// whose HEAD cannot be counted: the hook must not index what it could not size.
// It returns the skip line to print, or "" when the run may proceed.
func hookBigRepoSkip(ctx context.Context, dir string) string {
	n, ok, err := index.HeadIndexableFiles(ctx, dir)
	if err != nil {
		return fmt.Sprintf("leankg index --hook: skipped %s: cannot count HEAD files: %v", dir, err)
	}
	limit := hookLimit("LEANKG_HOOK_MAX_FILES", hookMaxFilesDefault)
	if !ok || n <= limit {
		return ""
	}
	return fmt.Sprintf("leankg index --hook: skipped %s: %d indexable files in HEAD exceeds LEANKG_HOOK_MAX_FILES=%d; run it manually: leankg index %s",
		dir, n, limit, dir)
}

// embedConfigFromEnv reads the LEANKG_EMBED_* environment: the one place the
// command reads it for the embed provider. The configuration is returned even
// when a variable is malformed, so the caller can name the provider it meant.
func embedConfigFromEnv() (embed.Config, error) {
	return embedenv.Load(os.Getenv)
}

// errEmbedNotAsked is the skip reason of a verb that embeds nobody asked for.
var errEmbedNotAsked = errors.New("not asked for: pass --embed or set LEANKG_EMBED_PROVIDER or LEANKG_EMBED_BASE_URL")

// embedStart is the start function for the configuration cfg names (a spawning
// start for a manual run). It starts nothing unless embedding was asked for
// (embedenv.Asked; requested is the verb's --embed). A malformed configuration is returned by the function
// rather than by the caller, so it degrades the embed stage with its reason.
func embedStart(cfg embed.Config, cfgErr error, requested bool) func(context.Context) (embed.Provider, func(), error) {
	return func(ctx context.Context) (embed.Provider, func(), error) {
		if !embedenv.Asked(cfg, requested) {
			return nil, func() {}, errEmbedNotAsked
		}
		if cfgErr != nil {
			return nil, func() {}, cfgErr
		}
		return embed.Start(ctx, cfg)
	}
}

// startQueryEmbedder starts the query-time provider of a serve over dir, or
// returns nil when none is configured, "embed": false turns it off, or it will
// not start. release is never nil.
//
// A query-time embedder is an OPTION on the serve path, not a precondition: the
// engine serves exact (L1), fuzzy (L2), graph, memory, REST and UI without it,
// and the L3 rung already degrades with a reason when no embedder is wired
// (core.rungSemantic). So a provider that will not start — no llama.cpp
// installed, a port held by something else, a model that will not load — costs
// L3 and nothing else. It used to be log.Fatalf, which meant one failed sidecar
// took the whole MCP server down with it: an operator's server answered no
// health probe at all, and the client reported "unreachable" with no clue why
// (found 2026-10-03 driving xdev's autostart, where LEANKG_EMBED_SIDECAR_PORT
// pointed at a port a previous sidecar still held).
func startQueryEmbedder(ctx context.Context, dir string, cfg embed.Config, cfgErr error) (embed.Provider, func()) {
	noop := func() {}
	if !embedenv.Asked(cfg, false) || queryEmbedOff(dir) {
		return nil, noop
	}
	p, release, err := embedStart(cfg, cfgErr, false)(ctx)
	if err != nil {
		log.Printf("embed provider unavailable — serving without L3 semantic: %v", err)
		return nil, noop
	}
	return p, release
}

// queryEmbedOff reports whether "embed": false covers dir, and says so: no
// query, memory recall included, may then contact or wait for a provider.
func queryEmbedOff(dir string) bool {
	off := setupcfg.EmbedOffBy(dir)
	if off != "" {
		log.Printf("embed provider not used: turned off by %s", off)
	}
	return off != ""
}

// embedFromEnv is embedStart and its policy over the environment, for verbs
// that refresh the index and embed in one pass. requested is the verb's --embed.
func embedFromEnv(requested bool) (func(context.Context) (embed.Provider, func(), error), refresh.EmbedPolicy) {
	cfg, err := embedConfigFromEnv()
	policy := embedPolicy(cfg, err)
	policy.Requested = requested
	return embedStart(cfg, err, requested), policy
}

// embedPolicy lets the embed stage skip a sidecar with nothing to do; a
// malformed configuration is left for the start function to report.
func embedPolicy(cfg embed.Config, cfgErr error) refresh.EmbedPolicy {
	if cfgErr != nil {
		return refresh.EmbedPolicy{}
	}
	return refresh.EmbedPolicy{Config: &cfg}
}

// hookEmbedStart is the hook's provider policy for the embed stage. It attaches
// the provider (never spawns one), counts the backlog that run would embed, and
// refuses when that exceeds LEANKG_HOOK_MAX_EMBED. The refusal and a failed count
// come back as the stage's skip reason, so the hook prints one `embed skipped:`
// line and exits 0. Nothing is embedded before the gate passes.
func hookEmbedStart(st store.Backend, storeDir string, cfg embed.Config, cfgErr error) func(context.Context) (embed.Provider, func(), error) {
	return func(ctx context.Context) (embed.Provider, func(), error) {
		if cfgErr != nil {
			return nil, func() {}, cfgErr
		}
		p, release, err := embed.AttachHook(cfg)
		if err != nil {
			return nil, release, err
		}
		n, err := embed.IncrementalBacklog(ctx, st, p)
		if err != nil {
			release()
			return nil, func() {}, fmt.Errorf("cannot count embed backlog: %w", err)
		}
		if limit := hookLimit("LEANKG_HOOK_MAX_EMBED", hookMaxEmbedDefault); n > limit {
			release()
			return nil, func() {}, fmt.Errorf("%d elements need vectors, over LEANKG_HOOK_MAX_EMBED=%d; run it manually: leankg index %s", n, limit, storeDir)
		}
		return p, release, nil
	}
}

// indexStoreDir is the project directory whose .leankg an index run writes to:
// the project flag, else the target. With neither (`index --source <uri>` with no
// positional argument) it is the cwd (Rust find_project_root), never the
// filesystem root.
func indexStoreDir(project, target string) string {
	if project != "" {
		return project
	}
	if target != "" {
		return target
	}
	return "."
}

// runIndex performs a one-shot index run into the project store. A non-empty
// source is a --source URI whose tree is synced into <project>/.leankg/sources
// and indexed instead of target (Rust main.rs index path resolution). ctx is
// honoured between files: a done ctx stops the run with its error. A ctx that
// carries a spent index.WithBudget stops it between directories with
// index.ErrBudget. Either way the directories already written stay committed.
// The summary goes to out: a --stdio server's stdout is the MCP stream, so only
// the CLI verbs pass os.Stdout. The caller holds the store's index lock.
// indexMode is what `index` asks of runIndex beyond an update.
type indexMode struct {
	rebaseRoot, rebuild bool
	// run does the extraction in place of this process; nil extracts here.
	run index.Runner
	// at is the store a serving process resolved at its start; nil resolves it.
	at *store.OpenOptions
}

func runIndex(ctx context.Context, out io.Writer, project, target, source, refName, auth string, modes ...indexMode) error {
	var mode indexMode
	if len(modes) > 0 {
		mode = modes[0]
	}
	dir := indexStoreDir(project, target)
	noteStopsAt(optionsAt(mode.at, dir))
	indexTarget := target
	if source != "" {
		synced, err := sources.Resolve(ctx, dir, source, auth, refName, sources.CLIProgress{})
		if err != nil {
			return err
		}
		indexTarget = synced
	}
	// The walk root must EXIST. WalkDir treats a missing root as an empty tree,
	// so `leankg index ./nope` printed the ordinary success line and exited 0 —
	// after creating a store at the missing path, which every later signal
	// (status cold, doctor empty) then reported as a healthy project that
	// indexed nothing. A typo is the most common mistake this verb gets, and an
	// empty-but-real directory stays valid.
	if info, serr := os.Stat(indexTarget); serr != nil {
		if os.IsNotExist(serr) {
			return fmt.Errorf("refusing to index %s: no such file or directory (an empty existing directory indexes fine — this is a path that does not exist)", indexTarget)
		}
		return fmt.Errorf("refusing to index %s: %w", indexTarget, serr)
	} else if !info.IsDir() {
		return fmt.Errorf("refusing to index %s: not a directory", indexTarget)
	}
	// The store reconciles its file set against the walk: paths are relative to
	// the walk root, so walking anything other than the project root reads every
	// file outside it as deleted and sweeps it. `index . --source <path>` did
	// exactly that (the source replaced the project's own elements), so the two
	// roots must agree. Index the source as its own project instead.
	if same, serr := sameIndexRoot(dir, indexTarget); serr == nil && !same {
		return fmt.Errorf("refusing to index %s into the store of %s: the store's paths are relative to its project root, so reconciling against a different tree would delete every element outside it — run `leankg index %s` as its own project",
			indexTarget, dir, indexTarget)
	}
	// N1 self-heal: refill a missing project.project_path anchor before
	// deriving the schema, using THIS run's canonical identity (Rust
	// config::project::ensure_identity_fields_for_db).
	if abs, err := filepath.Abs(indexTarget); err == nil {
		if resolved, rerr := filepath.EvalSymlinks(abs); rerr == nil {
			abs = resolved
		}
		projectcfg.EnsureIdentityFieldsForDB(filepath.Join(dir, ".leankg"), abs)
	}
	st, err := openAt(ctx, mode.at, dir, store.RW)
	if err != nil {
		return fmt.Errorf("open store: %w", err)
	}
	defer st.Close()
	if err := st.Migrate(ctx); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	reg := langs.DefaultRegistry()
	if _, aerr := reg.Activate(ctx, indexTarget); aerr != nil {
		return fmt.Errorf("language detection: %w", aerr)
	}
	if mode.rebaseRoot {
		// The checkout moved: adopt the new root deliberately (RS-02 tripwire).
		if err := index.RebaseRoot(ctx, st, indexTarget); err != nil {
			return fmt.Errorf("rebase root: %w", err)
		}
	}
	run := index.IndexDirWith
	if mode.rebuild {
		run = index.Rebuild
	}
	var res index.Result
	if mode.run != nil {
		res, err = mode.run(ctx, indexTarget)
	} else {
		res, err = run(ctx, st, indexTarget, reg)
	}
	if err != nil {
		return fmt.Errorf("index %s: %w", indexTarget, err)
	}
	// elements and relationships are the STORED totals, read after the run, so
	// the line equals `leankg status`. res counts the writes attempted this run,
	// and the orphan sweep removes edges the run did not write.
	// The run already succeeded, so a count that cannot be read is a warning on
	// stderr with exit 0, and the summary keeps the figures it does have.
	// Files that could not be read or extracted; each was logged by name.
	failed := ""
	if res.Failed > 0 {
		failed = fmt.Sprintf(" failed=%d", res.Failed)
	}
	if note := res.NotPresentNote(); note != "" {
		failed += " (" + note + ")"
	}
	// Files read only in part, with up to three of their names.
	if part, perr := index.PartialFiles(ctx, st); perr != nil {
		fmt.Fprintf(os.Stderr, "index: warning: partly read files unavailable: %v\n", perr)
	} else if len(part) > 0 {
		failed += fmt.Sprintf(" partial=%d (%s)", len(part), strings.Join(part[:min(len(part), 3)], ", "))
	}
	elements, eerr := st.ElementCount(ctx)
	relationships, rerr := st.RelationshipCount(ctx)
	if cerr := errors.Join(eerr, rerr); cerr != nil {
		fmt.Fprintf(os.Stderr, "index: warning: stored totals unavailable: %v\n", cerr)
		fmt.Fprintf(out, "indexed %s: files=%d skipped=%d%s\n", indexTarget, res.Files, res.Skipped, failed)
	} else {
		fmt.Fprintf(out, "indexed %s: files=%d elements=%d relationships=%d skipped=%d%s\n",
			indexTarget, res.Files, elements, relationships, res.Skipped, failed)
	}
	// The count line ends the command with no obvious next step, and the one
	// that matters (wire an agent) lives in a different verb.
	fmt.Fprintln(out, "next: leankg install --target <client>  (claude-code | cursor | codex | gemini | opencode | omp | xdev)")

	// Issue #376: stamp the project in the fleet registry. Best-effort by
	// contract — a fleet-bookkeeping failure must never turn a successful index
	// into a failed command, and an unreachable registry (a Postgres fleet the
	// CLI cannot see) is exactly that. dir, not indexTarget: dir is the store's
	// project identity, which is what a portfolio child opens.
	registry := portfolioreg.Options{Engine: os.Getenv("LEANKG_DB_ENGINE")}
	if mode.at != nil {
		registry = portfolioreg.Options{Engine: mode.at.Engine, PGURL: mode.at.PGURL}
	} else {
		registry.PGURL = projectcfg.PGURL(dir)
	}
	if rerr := portfolioreg.RegisterAfterIndex(ctx, registry,
		st, dir); rerr != nil {
		fmt.Fprintf(os.Stderr, "index: portfolio registry: %v\n", rerr)
	}

	// Freshness bookkeeping: status/doctor compare the watermark against this
	// snapshot, and the CLI writer path bypasses the Engine — without it a
	// freshly indexed project reads as possibly_stale forever.
	if _, ierr := store.RefreshInventory(ctx, st); ierr != nil {
		fmt.Fprintf(os.Stderr, "%s: inventory snapshot: %v\n", "index", ierr)
	}
	return nil
}

// summarizeAfterIndex is the optional LLM-meaning pass (issue #297) after a
// successful runIndex: OFF unless opted in — summarizing spends tokens and
// indexing must never start calling an LLM just because one is configured for
// the query tier. Call it after releasing the index lock: the pass waits on the
// LLM for minutes, and takes the lock itself to write its nodes.
func summarizeAfterIndex(ctx context.Context, out io.Writer, dir string, at ...*store.OpenOptions) {
	if !summarize.AfterIndexEnabled() {
		return
	}
	st, err := openAt(ctx, append(at, nil)[0], dir, store.RW)
	if err != nil {
		fmt.Fprintf(os.Stderr, "index: post-index summarize skipped: open store: %v\n", err)
		return
	}
	defer st.Close()
	sr, ran, serr := summarize.RunAfterIndex(ctx, st, dir)
	switch {
	case !ran:
		return
	case serr != nil:
		fmt.Fprintf(os.Stderr, "index: post-index summarize skipped: %v\n", serr)
	default:
		fmt.Fprintln(out, sr.Summary())
	}
	if _, ierr := store.RefreshInventory(ctx, st); ierr != nil {
		fmt.Fprintf(os.Stderr, "index: inventory snapshot: %v\n", ierr)
	}
}

// indexEmbed runs the incremental embed that follows a successful index, on the
// project store at storeDir. A manual run may spawn the provider; the hook only
// attaches (embed.AttachHookProvider) and only within LEANKG_HOOK_MAX_EMBED
// (hookEmbedStart). Unasked (embedenv.Asked; requested is --embed) it does
// nothing, silently: vectors already stored stay as they are. It never fails the command: a skip or a failed embed prints
// one `embed skipped:` line and returns.
func indexEmbed(ctx context.Context, storeDir string, hook, requested bool) {
	cfg, cfgErr := embedConfigFromEnv()
	if !embedenv.Asked(cfg, requested) {
		return
	}
	st, err := openStore(ctx, storeDir, "", store.RW)
	if err != nil {
		fmt.Printf("embed skipped: open store: %v\n", err)
		return
	}
	defer st.Close()
	start, policy := embedStart(cfg, cfgErr, requested), embedPolicy(cfg, cfgErr)
	policy.Requested = requested
	if hook {
		start = hookEmbedStart(st, storeDir, cfg, cfgErr)
	}
	rep, skipped, err := refresh.EmbedStage(ctx, st, storeDir, start, "incremental", policy)
	switch {
	case err != nil:
		fmt.Printf("embed skipped: %v\n", err)
	case skipped != "":
		fmt.Printf("embed skipped: %s\n", skipped)
	default:
		fmt.Printf("embedded %d elements (%d failed)\n", rep.Embedded, rep.Failed)
	}
}

// parseInterspersed is cliargs.Interspersed for a verb that accepts at most
// max positionals (flags may appear before or after them). Every verb's flags
// go through this one parser, so `verb <positional> --flag` is never silently
// dropped.
func parseInterspersed(verb string, fs *flag.FlagSet, args []string, max int) ([]string, error) {
	return cliargs.Interspersed(verb, fs, args, max)
}

// sameIndexRoot reports whether two index roots are the same directory after
// absolutising and resolving symlinks (macOS /tmp vs /private/tmp is the classic
// mismatch). An unreadable path yields an error, which callers treat as "do not
// block the run" — the write itself will surface a real path problem.
func sameIndexRoot(a, b string) (bool, error) {
	norm := func(p string) (string, error) {
		if p == "" {
			p = "."
		}
		abs, err := filepath.Abs(p)
		if err != nil {
			return "", err
		}
		if r, err := filepath.EvalSymlinks(abs); err == nil {
			abs = r
		}
		return abs, nil
	}
	na, err := norm(a)
	if err != nil {
		return false, err
	}
	nb, err := norm(b)
	if err != nil {
		return false, err
	}
	return na == nb, nil
}

// embedAsked reports whether the environment alone asks for embeddings.
func embedAsked() bool {
	cfg, _ := embedConfigFromEnv()
	return embedenv.Asked(cfg, false)
}
