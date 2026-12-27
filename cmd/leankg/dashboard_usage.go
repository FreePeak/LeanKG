package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sync"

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

// readCode is the read-only code side of `leankg dashboard`; all fields are nil
// for a directory that was never indexed.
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
	if err != nil || !ok {
		return readCode{}, err
	}
	st, err := openStore(ctx, abs, "", store.RO)
	if err != nil {
		return readCode{}, fmt.Errorf("open the index of %s: %w", abs, err)
	}
	engine := core.New(st, core.Options{ProjectDir: abs})
	router := projects.NewRouter(abs, projects.Config{
		ExtraDirs:  projects.ParseDirs(os.Getenv("LEANKG_PROJECT_DIRS")),
		Mode:       store.RO,
		EngineName: eng,
		PGURL:      url,
		Logf:       log.Printf,
	})
	router.SeedDefault(&projects.Project{Dir: abs, Name: filepath.Base(abs), Store: st, Engine: engine})
	return readCode{st: st, engine: engine, router: router}, nil
}

// guardHomeLedger keeps the protection of the usage ledger independent of the
// folder a listener was started in. The ledger is one per home and holds rows
// of many projects, so while st, the store this listener authenticates
// against, has accounts off, accounts on in any other store of the home close
// the usage API. A caller of a listener with accounts on has already passed
// the server admin check.
//
// A store that cannot be read is logged once and passed over, unless this
// process has read it with accounts on. That is safe because accounts keep out
// callers over the network, and none of them can damage a store: whoever can is
// the home's own user, who can read the ledger file directly. With accounts off
// the usage API still answers only on loopback, or to the --token holder.
func guardHomeLedger(st auth.Store, next http.Handler) http.Handler {
	gate := &homeGate{accounts: map[string]bool{}, told: map[string]bool{}}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !servingGate(r.Context(), st)() {
			if path := gate.gatedStore(r.Context()); path != "" {
				log.Printf("dashboard: usage data refused: accounts are on in %s", path)
				httpx.WriteMessage(w, http.StatusForbidden, "accounts are on in another LeanKG store of this home: "+
					"start the dashboard from the project that has them and send a server admin token")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// homeGate is what a listener has seen of the other stores of its home.
type homeGate struct {
	mu       sync.Mutex
	accounts map[string]bool // store files last read with accounts on
	told     map[string]bool // unreadable ones already logged
}

// gatedStore names a store of this home that has accounts on, or "". The stores
// are the shared one and those of the projects the usage ledger holds rows
// about, in either layout.
func (g *homeGate) gatedStore(ctx context.Context) string {
	g.mu.Lock()
	defer g.mu.Unlock()
	dirs, err := telemetry.Projects(ctx, telemetry.Home())
	if err != nil {
		g.unreadable(telemetry.DBPath(telemetry.Home()), err)
	}
	seen := map[string]bool{}
	gated := func(dir, path string) bool {
		if seen[path] {
			return false
		}
		seen[path] = true
		on, err := storeAccounts(ctx, dir, path)
		if err != nil {
			g.unreadable(path, err)
			return g.accounts[path]
		}
		g.accounts[path] = on
		return on
	}
	// The shared store is read as the current directory's: tokens are not
	// kept per project.
	if path := store.DefaultDBPath(); gated(".", path) {
		return path
	}
	for _, dir := range dirs {
		for _, path := range []string{store.SQLitePath(dir), filepath.Join(dir, ".leankg", "leankg.db")} {
			if gated(dir, path) {
				return path
			}
		}
	}
	return ""
}

func (g *homeGate) unreadable(path string, err error) {
	if !g.told[path] {
		g.told[path] = true
		log.Printf("dashboard: cannot read %s, so its accounts are not known: %v", path, err)
	}
}

// storeAccounts reports whether the store file at path has accounts on. No
// file means no accounts.
func storeAccounts(ctx context.Context, dir, path string) (bool, error) {
	if _, err := os.Stat(path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	st, err := openStoreWith(ctx, dir, store.EngineSQLite, path, store.RO)
	if err != nil {
		return false, err
	}
	defer st.Close()
	return auth.GateEnabled(ctx, st)
}
