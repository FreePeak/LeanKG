package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"

	"github.com/FreePeak/LeanKG/internal/auth"
	"github.com/FreePeak/LeanKG/internal/projectcfg"
	"github.com/FreePeak/LeanKG/internal/projects"
	"github.com/FreePeak/LeanKG/internal/servebind"
	"github.com/FreePeak/LeanKG/internal/setupcfg"
	"github.com/FreePeak/LeanKG/internal/store"
)

// openStore opens the store for one project directory, resolving the
// standalone path (FR-P2): an explicit dbPath wins, else the configured
// standalone path (LEANKG_DB_PATH or leankg.yaml db.standalone_db_path), else
// the shared store (or <project>/.leankg/leankg.db with
// LEANKG_STORE_LAYOUT=project). The engine is LEANKG_DB_ENGINE.
func openStore(ctx context.Context, dir, dbPath string, mode store.Mode) (store.Backend, error) {
	return openStoreWith(ctx, dir, "", dbPath, mode)
}

// openStoreWith is the ONE place a cmd/leankg store is opened. An explicit
// engine (a --engine flag) wins; "" takes LEANKG_DB_ENGINE, else sqlite. An
// explicit dbPath (a --db flag) wins; "" takes the standalone path. The
// PostgreSQL DSN is projectcfg.PGURL(dir) in every case, so the flag, the
// environment and leankg.yaml resolve through the same precedence.
//
// Before this existed, `serve` and `writer` opened their stores through
// different calls: the writer ignored LEANKG_DB_PATH, the leankg.yaml anchor
// and the PostgreSQL engine, and gc and vacuum read --engine and then dropped it.
func openStoreWith(ctx context.Context, dir, engine, dbPath string, mode store.Mode) (store.Backend, error) {
	if engine == "" {
		engine = envOr("LEANKG_DB_ENGINE", "sqlite")
	}
	if dbPath == "" {
		dbPath = projectcfg.StandaloneDBPath(dir)
	}
	return store.OpenBackend(ctx, store.OpenOptions{ProjectDir: dir, Engine: engine, PGURL: projectcfg.PGURL(dir), DBPath: dbPath, Mode: mode})
}

// parentStorePath is dbPath, except where serve would create the per-project
// store in a folder that only holds repositories: then it is a file outside
// it, removed by remove, so the parent stays untouched and the repositories
// below answer. A store that already exists there is used as it is.
func parentStorePath(ctx context.Context, dir, engine, dbPath string) (path string, remove func(), err error) {
	remove = func() {}
	if engine == "" {
		engine = envOr("LEANKG_DB_ENGINE", "sqlite")
	}
	if engine != store.EngineSQLite || dbPath != "" || projectcfg.StandaloneDBPath(dir) != "" ||
		os.Getenv(store.StoreLayoutEnv) != store.StoreLayoutProject {
		return dbPath, remove, nil
	}
	if _, err := os.Stat(store.DefaultStorePath(dir)); !errors.Is(err, os.ErrNotExist) || !repoParent(ctx, dir) {
		return dbPath, remove, nil
	}
	tmp, err := os.MkdirTemp("", "leankg-parent-*")
	if err != nil {
		return "", remove, fmt.Errorf("serve: %w", err)
	}
	log.Printf("%s holds repositories and is indexed as none; they answer, and nothing is stored in it", dir)
	return filepath.Join(tmp, "leankg.db"), func() { _ = os.RemoveAll(tmp) }, nil
}

// openAt opens the store at names, in mode; nil is the one openStore gives dir.
func openAt(ctx context.Context, at *store.OpenOptions, dir string, mode store.Mode) (store.Backend, error) {
	if at == nil {
		return openStore(ctx, dir, "", mode)
	}
	o := *at
	o.Mode = mode
	return store.OpenBackend(ctx, o)
}

// openStoreOfParent opens, in `index --worker`, the store the parent process
// named (workerEnv): not openStore, whose location the repository can choose.
func openStoreOfParent(ctx context.Context, dir string) (store.Backend, error) {
	return store.OpenBackend(ctx, store.OpenOptions{ProjectDir: dir, Engine: os.Getenv("LEANKG_DB_ENGINE"),
		PGURL: os.Getenv("LEANKG_PG_URL"), DBPath: os.Getenv(store.StandalonePathEnv), Mode: store.RW})
}

// anchorProjectDir applies the leankg.yaml project.project_path / project.root
// anchor that serve applies before it opens its store, so the writer and serve
// resolve the same project directory. A standalone store names its own file
// (LEANKG_DB_PATH or leankg.yaml db.standalone_db_path), so its directory is
// not anchored.
func anchorProjectDir(dir string) string {
	if projectcfg.StandaloneDBPath(dir) != "" {
		return dir
	}
	if dbDir := filepath.Join(dir, ".leankg"); projectcfg.ResolveProjectDBDir(dbDir) != dbDir {
		return filepath.Dir(projectcfg.ResolveProjectRoot(dbDir))
	}
	return dir
}

// markSharedServe records, before serve resolves anything from dir's files,
// that dir is served next to other projects. The router does the same for the
// projects it routes.
func markSharedServe(dir string, hosted bool) {
	if hosted || len(projects.ParseDirs(os.Getenv("LEANKG_PROJECT_DIRS"))) > 0 {
		setupcfg.MarkShared(dir)
	}
}

// exposedBy says why others can reach a serve listening on addrs from the start,
// "" when every listener is on loopback (setupcfg.Serving).
func exposedBy(addrs ...string) string {
	for _, addr := range addrs {
		if addr != "" && !servebind.IsLoopback(addr) {
			return "a listener is reachable beyond loopback"
		}
	}
	return ""
}

// servingGate reports whether st authenticates callers (setupcfg.Serving). An
// unknown state counts as gated, the stricter side for repository settings.
func servingGate(ctx context.Context, st auth.Store) func() bool {
	ctx = context.WithoutCancel(ctx)
	return func() bool {
		gated, err := auth.GateEnabled(ctx, st)
		return gated || err != nil
	}
}

// logRepoTrust says once, at start, how the repository's settings are treated.
func logRepoTrust(dir string) {
	why := setupcfg.Distrust(dir)
	if why == "" {
		log.Printf("repository settings: trusted: leankg.yaml may name language servers and links are followed")
		return
	}
	log.Printf("repository settings: not trusted (%s): leankg.yaml runs no command and links out of the project are refused", why)
}
