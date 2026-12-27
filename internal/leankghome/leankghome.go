// Package leankghome resolves the per-user LeanKG directory: $LEANKG_HOME,
// else $HOME/.leankg. It is the one home of the files LeanKG keeps for a user
// outside any repository: registry.json, portfolio.db, telemetry.db, the
// memory banks, the pinned embedding models and the shared leankg.db store.
// It also says how LeanKG makes and opens the SQLite databases it keeps.
//
// The package is a leaf on purpose: store, telemetry and the CLI all need the
// same answer and none of them may import the others for it.
package leankghome

import (
	"os"
	"path/filepath"
)

// Dir returns the per-user LeanKG directory. HOME unset or unresolvable falls
// back to .leankg in the process working directory (the historical behaviour).
func Dir() string {
	if h := os.Getenv("LEANKG_HOME"); h != "" {
		return h
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ".leankg"
	}
	return filepath.Join(home, ".leankg")
}

// DBPath is the shared SQLite store under Dir.
func DBPath() string { return filepath.Join(Dir(), "leankg.db") }
