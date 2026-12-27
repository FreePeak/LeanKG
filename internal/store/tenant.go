package store

import (
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"strings"
)

// StandaloneProjectID is the tenant key used when no project directory is
// named: a standalone store opened through --db or LEANKG_DB_PATH. It is a
// fixed key, not a hash of the process working directory, so two runs from
// different directories read the same rows.
const StandaloneProjectID = "standalone"

// ProjectID returns the stable tenant key of one project inside the shared
// store: 16 hex characters of sha256(canonical absolute projectDir). It is
// the SQLite analogue of the PostgreSQL per-project schema name
// (pgSchemaForDir), derived from the same digest, so both backends agree on
// what "the same project" means.
//
// An empty projectDir yields StandaloneProjectID rather than a hash of the
// current directory.
func ProjectID(projectDir string) string {
	if strings.TrimSpace(projectDir) == "" {
		return StandaloneProjectID
	}
	id, err := projectIDForDir(projectDir)
	if err != nil {
		return StandaloneProjectID
	}
	return id
}

// projectIDForDir hashes the canonical project directory. Only filepath.Abs
// can fail; a path that does not exist still hashes (a registered project may
// be temporarily unmounted).
func projectIDForDir(projectDir string) (string, error) {
	abs, err := filepath.Abs(projectDir)
	if err != nil {
		return "", err
	}
	h := sha256.Sum256([]byte(canonicalProjectDir(abs)))
	return hex.EncodeToString(h[:])[:16], nil
}

// canonicalProjectDir resolves symlinks on the part of abs that exists. A
// directory whose leaf does not exist yet must hash the same before and after
// it is created: resolving only the whole path would make /var/x (missing)
// and /private/var/x (present) two different tenants on macOS.
func canonicalProjectDir(abs string) string {
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		return resolved
	}
	rest := ""
	for cur := abs; ; {
		parent := filepath.Dir(cur)
		if parent == cur {
			return abs
		}
		base := filepath.Base(cur)
		if rest == "" {
			rest = base
		} else {
			rest = filepath.Join(base, rest)
		}
		cur = parent
		if resolved, err := filepath.EvalSymlinks(cur); err == nil {
			return filepath.Join(resolved, rest)
		}
	}
}

// isBusy reports whether err is SQLite refusing because another connection
// holds a lock it needs.
func isBusy(err error) bool {
	return err != nil && strings.Contains(err.Error(), "SQLITE_BUSY")
}

// isNoSuchTable reports whether err is SQLite's "no such table" (a partial
// synthetic schema that predates the table a probe looked for).
func isNoSuchTable(err error) bool {
	return err != nil && strings.Contains(err.Error(), "no such table")
}
