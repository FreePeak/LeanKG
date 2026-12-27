package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"

	"github.com/FreePeak/LeanKG/internal/core"
	"github.com/FreePeak/LeanKG/internal/dashboard"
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
