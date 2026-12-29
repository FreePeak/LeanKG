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
	"os/user"
	"path/filepath"
	"strconv"
	"testing"
)

// Dir returns the per-user LeanKG directory. HOME unset or unresolvable falls
// back to .leankg in the process working directory (the historical behaviour).
func Dir() string {
	if h := os.Getenv("LEANKG_HOME"); h != "" {
		return h
	}
	home, err := os.UserHomeDir()
	if err != nil {
		home = ""
	}
	return Under(home)
}

// testHome stands in for the account's home in a test process.
func testHome() string {
	return filepath.Join(os.TempDir(), "leankg-test-home-"+strconv.Itoa(os.Getpid()))
}

// RemoveTestHome removes what this test process wrote into its stand-in home. A
// TestMain calls it after its tests.
func RemoveTestHome() { _ = os.RemoveAll(testHome()) }

// Under is the LeanKG directory inside home, whatever LEANKG_HOME says. Under
// go test the account's own home is replaced by a temporary directory, so a
// test that forgets to set a home cannot reach the user's files.
func Under(home string) string {
	if home == "" {
		return ".leankg"
	}
	if testing.Testing() {
		if u, err := user.Current(); err == nil && filepath.Clean(home) == filepath.Clean(u.HomeDir) {
			home = testHome()
		}
	}
	return filepath.Join(home, ".leankg")
}

// DBPath is the shared SQLite store under Dir.
func DBPath() string { return filepath.Join(Dir(), "leankg.db") }
