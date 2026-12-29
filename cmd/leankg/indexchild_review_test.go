package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/FreePeak/LeanKG/internal/flock"
	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/index/indextest"
	"github.com/FreePeak/LeanKG/internal/store"
)

func elementsIn(t *testing.T, dir, db string) int {
	t.Helper()
	st, err := openStore(t.Context(), dir, db, store.RO)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	n, err := st.ElementCount(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// A repository that names another store while the server runs does not move
// what the server's child writes.
func TestAChildKeepsTheStoreItsServerOpened(t *testing.T) {
	needCLI(t)
	isolateIndex(t)
	t.Setenv("LEANKG_SKIP_FRESHNESS_CHECK", "1")
	dir, other := writeSourceTree(t, 3), filepath.Join(t.TempDir(), "other.db")
	got := serveSteps(t, dir, nil, func() {
		if err := os.WriteFile(filepath.Join(dir, "leankg.yaml"), []byte("db:\n  standalone_db_path: "+other+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}, importCall)[0]
	if _, err := os.Stat(other); !os.IsNotExist(err) {
		t.Errorf("the child wrote the store the repository named later: %.200s", got)
	}
	if err := os.Remove(filepath.Join(dir, "leankg.yaml")); err != nil {
		t.Fatal(err)
	}
	if n := elementsIn(t, dir, ""); n == 0 {
		t.Error("the server's store has nothing")
	}
}

// The lock of the automatic index writes nothing into the repository.
func TestTheAutomaticIndexLockStaysOutOfTheRepository(t *testing.T) {
	for _, how := range []string{"a link out of it", ".leankg cannot be written"} {
		t.Run(how, func(t *testing.T) {
			isolateIndex(t)
			t.Setenv(store.StoreLayoutEnv, "")
			t.Setenv("LEANKG_SKIP_FRESHNESS_CHECK", "")
			t.Setenv("LEANKG_SETUP_MODE", "auto")
			dir, outside := writeSourceTree(t, 3), filepath.Join(t.TempDir(), "made")
			leankg := filepath.Join(dir, ".leankg")
			for _, d := range []string{leankg, filepath.Join(dir, ".git")} {
				if err := os.Mkdir(d, 0o755); err != nil {
					t.Fatal(err)
				}
			}
			st, err := openStore(t.Context(), dir, "", store.RW)
			if err != nil {
				t.Fatal(err)
			}
			defer st.Close()
			if err := st.Migrate(t.Context()); err != nil {
				t.Fatal(err)
			}
			if how == "a link out of it" {
				err = os.Symlink(outside, filepath.Join(leankg, "autoindex.lock"))
			} else {
				err = os.Chmod(leankg, 0o555)
				t.Cleanup(func() { _ = os.Chmod(leankg, 0o755) })
			}
			if err != nil {
				t.Fatal(err)
			}
			run, calls := indextest.New(t, index.Result{})
			maybeAutoIndexOnStart(t.Context(), dir, false, run)
			if *calls != 1 {
				t.Errorf("%d runs", *calls)
			}
			if _, err := os.Lstat(outside); !os.IsNotExist(err) {
				t.Error("a file was made outside the repository")
			}
		})
	}
}

// A server whose binary was replaced or removed says to restart it.
func TestAChangedBinaryAsksForARestart(t *testing.T) {
	needCLI(t)
	isolateIndex(t)
	dir := writeSourceTree(t, 1)
	out, err := exec.CommandContext(t.Context(), cliBin, "index", "--worker=0.0.0-other", "--project", dir, dir).CombinedOutput()
	if err == nil || !strings.Contains(string(out), "restart the server") {
		t.Errorf("another version: %v %s", err, out)
	}
	real := indexExe
	defer func() { indexExe = real }()
	indexExe = func() (string, error) { return filepath.Join(dir, "gone"), nil }
	if _, err := envRunner(dir)(t.Context(), dir); err == nil || !strings.Contains(err.Error(), "restart the server") {
		t.Errorf("no binary: %v", err)
	}
}

func TestACrashedChildSaysHowItEnded(t *testing.T) {
	real := indexExe
	defer func() { indexExe = real }()
	exe := fakeLeankg(t, `echo "goroutine 1 [running]:" >&2; kill -9 $$`)
	indexExe = func() (string, error) { return exe, nil }
	_, err := envRunner(t.TempDir())(t.Context(), t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "signal: killed") || !strings.Contains(err.Error(), "goroutine 1") {
		t.Errorf("%v", err)
	}
}

func TestAWorkerGivesUpOnALockAsItsCallerSays(t *testing.T) {
	needCLI(t)
	isolateIndex(t)
	dir := writeSourceTree(t, 1)
	unlock, err := index.TryLock(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, cliBin, "index", "--worker="+Version(), "--lock-wait=0s", "--project", dir, dir)
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	out, _ := cmd.CombinedOutput()
	if ctx.Err() != nil || !strings.Contains(string(out), flock.ErrHeld.Error()) {
		t.Errorf("%v %s", ctx.Err(), out)
	}
}

func TestChildArgsDropEveryFormOfTheListFlag(t *testing.T) {
	got := childArgs([]string{"--repos=1", "-repos=TRUE", "--repos", "--rebuild", "/d"}, "repos", "/d")
	if !slices.Equal(got, []string{"--rebuild"}) {
		t.Errorf("%q", got)
	}
}
