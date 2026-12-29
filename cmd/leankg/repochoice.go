package main

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/FreePeak/LeanKG/internal/gitobj"
	"github.com/FreePeak/LeanKG/internal/pathguard"
	"github.com/FreePeak/LeanKG/internal/projectcfg"
	"github.com/FreePeak/LeanKG/internal/setupcfg"
	"github.com/FreePeak/LeanKG/internal/store"
)

// A listening server does not start on a store or a root that the repository
// chose: whoever can push to it would swap the accounts that guard the server,
// or widen what it serves. Ignoring a setting instead could open an empty store
// that has no accounts,
// so the operator has to decide. It holds on loopback too: a proxy or another
// local user reaches that, and the accounts that would say so are in the store.

// serveDir is anchorProjectDir for serve. A listening one is refused first when
// the repository chose its store or a root outside itself.
func serveDir(ctx context.Context, dir, engine, dbFlag string, listening bool) (string, error) {
	if !listening {
		return anchorProjectDir(dir), nil
	}
	repo := dir
	if top, ok := gitobj.TopLevel(ctx, dir); ok {
		repo = top
	}
	if err := refuseNamedStore(dir, repo, engine, dbFlag); err != nil {
		return "", err
	}
	if err := refuseOutsideRoot(dir, repo); err != nil {
		return "", err
	}
	dir = anchorProjectDir(dir)
	if engine != store.EngineSQLite || setupcfg.OperatorTrusts(dir) {
		return dir, nil
	}
	path := cmp.Or(dbFlag, projectcfg.StandaloneDBPath(dir), store.DefaultStorePath(dir))
	return dir, refuseTrackedStore(ctx, repo, path)
}

// refuseNamedStore refuses a store setting in a leankg.yaml of the repository
// that the operator's flag or environment does not override.
func refuseNamedStore(dir, repo, engine, dbFlag string) error {
	var file, setting, instead string
	switch {
	case engine == store.EnginePostgres && os.Getenv("LEANKG_PG_URL") == "":
		if db := projectcfg.DBConfigFromDir(dir); db != nil && db.URL != "" {
			file, setting, instead = projectcfg.NearestConfig(dir), "db.url", "LEANKG_PG_URL"
		}
	case engine == store.EngineSQLite && dbFlag == "" && os.Getenv(store.StandalonePathEnv) == "":
		if path, at := store.RepoStandaloneDBPath(dir); path != "" {
			file, setting, instead = at, "db.standalone_db_path", store.StandalonePathEnv+" or --db"
		}
	}
	// A leankg.yaml above the repository is the operator's own.
	if setting == "" || pathguard.Escapes(filepath.Dir(file), repo) || setupcfg.OperatorTrusts(dir) {
		return nil
	}
	return fmt.Errorf("refusing to serve: %s sets %s, so whoever can push to the repository chooses the store and its accounts; "+
		"name the store yourself with %s, or remove the setting (%s=1 accepts it, not with a webhook secret)",
		file, setting, instead, setupcfg.TrustRepoEnv)
}

// refuseOutsideRoot refuses a project.project_path or project.root anchor that
// would move the server out of the repository. Nothing moves while a standalone
// store is named (anchorProjectDir).
func refuseOutsideRoot(dir, repo string) error {
	if projectcfg.StandaloneDBPath(dir) != "" || setupcfg.OperatorTrusts(dir) {
		return nil
	}
	dbDir := filepath.Join(dir, ".leankg")
	at := projectcfg.Anchor(dbDir)
	if at == dbDir {
		return nil
	}
	// The server moves to the folder holding what .leankg resolves to.
	to := at
	if real, err := filepath.EvalSymlinks(at); err == nil {
		to = real
	}
	if !pathguard.Escapes(filepath.Dir(to), repo) {
		return nil
	}
	return fmt.Errorf("refusing to serve: %s sets project.project_path or project.root to a folder outside the repository, "+
		"so whoever can push to the repository chooses what is served; serve the folder you mean with --project, "+
		"name the store with %s, or remove the setting (%s=1 accepts it, not with a webhook secret)",
		projectcfg.ConfigPath(dbDir), store.StandalonePathEnv, setupcfg.TrustRepoEnv)
}

// refuseTrackedStore refuses a store file that git tracks, or one reached
// through a tracked link inside the repository: whoever committed it wrote the
// accounts in it, or chose where it is created.
func refuseTrackedStore(ctx context.Context, repo, path string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	// SQLite replays a write-ahead log or journal it finds beside the file.
	candidates := []string{abs, abs + "-wal", abs + "-journal", abs + "-shm"}
	for p := filepath.Dir(abs); p != filepath.Dir(p); p = filepath.Dir(p) {
		if fi, err := os.Lstat(p); err == nil && fi.Mode()&os.ModeSymlink != 0 && !pathguard.Escapes(filepath.Dir(p), repo) {
			candidates = append(candidates, p)
		}
	}
	for _, p := range candidates {
		if _, err := os.Lstat(p); err != nil {
			continue
		}
		tracked, err := gitTracks(ctx, p)
		if err != nil {
			return fmt.Errorf("refusing to serve: %w", err)
		}
		if tracked {
			return fmt.Errorf("refusing to serve: git tracks %s, so the store and its accounts are whatever was committed; "+
				"name a store outside the repository with %s or --db, or stop tracking it (%s=1 accepts it, not with a webhook secret)",
				p, store.StandalonePathEnv, setupcfg.TrustRepoEnv)
		}
	}
	return nil
}
