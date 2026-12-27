package store

import (
	"os"
	"path/filepath"

	"github.com/FreePeak/LeanKG/internal/leankghome"
	"github.com/FreePeak/LeanKG/internal/setupcfg"
	"gopkg.in/yaml.v3"
)

// StandalonePathEnv names the environment variable that overrides the SQLite
// store location (FR-P2): the project directory becomes optional and the user
// owns the store.
const StandalonePathEnv = "LEANKG_DB_PATH"

// StoreLayoutEnv opts out of the shared store: LEANKG_STORE_LAYOUT=project
// puts the database back at <project>/.leankg/leankg.db instead of the
// shared $LEANKG_HOME/leankg.db.
const StoreLayoutEnv = "LEANKG_STORE_LAYOUT"

// StoreLayoutProject is the per-repository layout (LEANKG_STORE_LAYOUT=project).
const StoreLayoutProject = "project"

// DefaultDBPath is the shared SQLite store every project reads its slice of:
// $LEANKG_HOME/leankg.db, else ~/.leankg/leankg.db.
func DefaultDBPath() string { return leankghome.DBPath() }

// DefaultStorePath resolves the SQLite store a project uses when neither
// LEANKG_DB_PATH nor leankg.yaml db.standalone_db_path names a file:
// LEANKG_STORE_LAYOUT=project keeps the old per-repository layout
// (<project>/.leankg/leankg.db); anything else uses the shared DefaultDBPath.
func DefaultStorePath(projectDir string) string {
	if os.Getenv(StoreLayoutEnv) == StoreLayoutProject {
		return filepath.Join(projectDir, ".leankg", "leankg.db")
	}
	return DefaultDBPath()
}

// StandaloneDBPath is the configured SQLite store path for one project
// directory: LEANKG_DB_PATH > the nearest leankg.yaml
// `db.standalone_db_path` > "" (the caller then uses DefaultStorePath: the
// shared store, or <project>/.leankg/leankg.db with LEANKG_STORE_LAYOUT=project).
// A process that indexes content other people control takes the environment
// only: a pushed leankg.yaml never chooses where a database is created.
//
// It lives in store, not projectcfg, because OpenBackend is the ONE place every
// verb opens a store and store cannot import projectcfg (projectcfg → lsp →
// store). projectcfg.StandaloneDBPath delegates here, so the precedence is
// defined once and both the CLI and the store agree.
func StandaloneDBPath(dir string) string {
	if v := os.Getenv(StandalonePathEnv); v != "" {
		return v
	}
	p, _ := RepoStandaloneDBPath(dir)
	if p == "" {
		return ""
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		abs = dir
	}
	if setupcfg.IgnoreRepoStoreSetting(abs, "db.standalone_db_path") {
		return ""
	}
	return p
}

// RepoStandaloneDBPath is db.standalone_db_path as written and the leankg.yaml
// that says it, or "". StandaloneDBPath decides whether it is used.
func RepoStandaloneDBPath(dir string) (path, file string) {
	// The FIRST leankg.yaml walking up is authoritative: a missing or
	// unreadable file stops the walk rather than continuing to a parent that
	// is a different project.
	abs, err := filepath.Abs(dir)
	if err != nil {
		abs = dir
	}
	for d := abs; ; {
		file = filepath.Join(d, "leankg.yaml")
		data, err := setupcfg.ReadRepoFile(d, file)
		if err == nil {
			var cfg struct {
				DB struct {
					StandaloneDBPath string `yaml:"standalone_db_path"`
				} `yaml:"db"`
			}
			if yaml.Unmarshal(data, &cfg) != nil {
				return "", "" // malformed document: no override, never a guess
			}
			return cfg.DB.StandaloneDBPath, file
		}
		parent := filepath.Dir(d)
		if parent == d {
			return "", ""
		}
		d = parent
	}
}
