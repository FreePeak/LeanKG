package main

import (
	"context"
	"errors"
	"fmt"
	"github.com/FreePeak/LeanKG/internal/portfolioreg"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"

	"github.com/FreePeak/LeanKG/internal/auth"
	"github.com/FreePeak/LeanKG/internal/core"
	"github.com/FreePeak/LeanKG/internal/dashboard"
	"github.com/FreePeak/LeanKG/internal/httpx"
	"github.com/FreePeak/LeanKG/internal/projectcfg"
	"github.com/FreePeak/LeanKG/internal/projects"
	"github.com/FreePeak/LeanKG/internal/sessionlink/all"
	"github.com/FreePeak/LeanKG/internal/store"
	"github.com/FreePeak/LeanKG/internal/telemetry"
)

// newUsageServer is the usage API of both `leankg dashboard` and `serve --ui`,
// over the projects router serves (nil: no code).
func newUsageServer(router *projects.Router, opts dashboard.Options) (*dashboard.Server, error) {
	opts.Home, opts.Adapters = telemetry.Home(), all.Adapters()
	// The knowledge page is `leankg harness status`, which writes nothing.
	if home, err := os.UserHomeDir(); err == nil {
		h := harnessState(home)
		opts.Harness = &h
	}
	if router != nil {
		opts.Dirs = router.List
		opts.States = router.States
		opts.Probe = func() (func(context.Context, string) bool, func()) {
			has, done := router.Probe()
			return func(ctx context.Context, dir string) bool {
				yes, err := has(ctx, dir)
				if err != nil {
					log.Printf("dashboard: project index: %v", err)
				}
				return yes
			}, done
		}
		opts.Open = func(ctx context.Context, dir string) (dashboard.Code, func(), error) {
			p, release, err := router.Open(ctx, dir)
			if err != nil {
				return nil, nil, err
			}
			return p.Engine, release, nil
		}
	}
	return dashboard.New(opts)
}

// listRegistered lets `leankg dashboard` list every project that has an index,
// not only the one it was started in. `serve` does not: it routes MCP and REST
// calls by the same router, so a page view would add projects to them.
func listRegistered(router *projects.Router, opts *dashboard.Options) {
	if router == nil {
		return
	}
	opts.Known = registeredDirs
	opts.Add = func(ctx context.Context, dir string) bool { return addIndexed(ctx, router, dir) }
}

// registeredDirs are the directories `leankg index` has registered.
func registeredDirs(ctx context.Context) []string {
	rows, err := portfolioreg.Projects(ctx, portfolioOptions("", "."))
	if err != nil && !errors.Is(err, portfolioreg.ErrNoRegistry) {
		log.Printf("dashboard: project registry: %v", err)
	}
	var dirs []string
	for _, p := range rows {
		dirs = append(dirs, p.Dir)
	}
	return dirs
}

// addIndexed lets router serve dir when a store of its own or the shared store
// is there. A store other than the listener's with accounts on is left out: the
// listener's gate does not speak for it.
func addIndexed(ctx context.Context, router *projects.Router, dir string) bool {
	if slices.Contains(router.List(), dir) {
		return true
	}
	engine := os.Getenv("LEANKG_DB_ENGINE")
	if engine == store.EnginePostgres {
		return false // only the served directories
	}
	if ok, err := store.Exists(ctx, dir, engine, ""); err != nil || !ok {
		return false
	}
	if path := store.SQLitePath(dir); path != store.SQLitePath(router.Default()) {
		if on, err := storeAccounts(ctx, path); err != nil || on {
			return false
		}
	}
	return router.Add(dir) == nil
}

// readCode is the read-only code side of `leankg dashboard`; st and engine are
// nil for a directory without a store.
type readCode struct {
	st     store.Backend
	engine *core.Engine
	router *projects.Router
}

func (c readCode) close() {
	if c.router != nil {
		_ = c.router.Close()
	}
	if c.st != nil {
		_ = c.st.Close()
	}
}

// openCodeReadOnly opens the store of dir without ever creating or migrating it.
func openCodeReadOnly(ctx context.Context, dir string) (readCode, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return readCode{}, err
	}
	eng, url := os.Getenv("LEANKG_DB_ENGINE"), projectcfg.PGURL(abs)
	ok, err := store.Exists(ctx, abs, eng, url)
	if err != nil {
		return readCode{}, err
	}
	config := projects.Config{
		ExtraDirs:  projects.ParseDirs(os.Getenv("LEANKG_PROJECT_DIRS")),
		Mode:       store.RO,
		EngineName: eng,
		PGURL:      url,
		MaxOpen:    64, // the page can list any number of projects
		Logf:       log.Printf,
	}
	if !ok {
		return readCode{router: projects.NewRouter(abs, config)}, nil
	}
	st, err := openStore(ctx, abs, "", store.RO)
	if err != nil {
		return readCode{}, fmt.Errorf("open the index of %s: %w", abs, err)
	}
	engine := core.New(st, core.Options{ProjectDir: abs})
	router := projects.NewRouter(abs, config)
	router.SeedDefault(&projects.Project{Dir: abs, Name: filepath.Base(abs), Store: st, Engine: engine})
	return readCode{st: st, engine: engine, router: router}, nil
}

// guardHomeLedger keeps the protection of the usage ledger independent of the
// folder a listener was started in. The ledger is one per home and holds rows
// of many projects, so while st, the store this listener authenticates
// against, has accounts off, a store the ledger remembers with accounts on
// closes the usage API (closedBy). A caller of a listener with accounts on has
// already passed the server admin check.
func guardHomeLedger(st auth.Store, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !servingGate(r.Context(), st)() {
			path, err := closedBy(r.Context())
			if err != nil {
				log.Printf("dashboard: usage data refused: cannot read %s: %v (see `leankg telemetry accounts`)", path, err)
				httpx.WriteMessage(w, http.StatusForbidden, "a LeanKG store of this home that had accounts is missing or cannot "+
					"be read, or the usage ledger cannot: the dashboard's log names the file. Restore it, or see "+
					"`leankg telemetry accounts` to forget a store that is gone")
				return
			}
			if path != "" {
				log.Printf("dashboard: usage data refused: accounts are on in %s", path)
				httpx.WriteMessage(w, http.StatusForbidden, "accounts are on in another LeanKG store of this home: "+
					"start the dashboard from the project that has them and send a server admin token")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}
