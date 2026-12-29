// The child the dashboard starts, run as the built binary.
package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/FreePeak/LeanKG/internal/gitobj/gittest"
	"github.com/FreePeak/LeanKG/internal/setupcfg"
	"github.com/FreePeak/LeanKG/internal/store"
)

func needCLI(t *testing.T) {
	t.Helper()
	if cliBin == "" {
		t.Skip("the binary is not built with -short")
	}
}

// A repository chosen on the page is not the one the operator configured.
func TestTheDashboardRunIgnoresTheRepositoryStoreSetting(t *testing.T) {
	needCLI(t)
	isolateIndex(t)
	for _, extra := range []string{"", "project:\n  root: ./sub\n"} {
		dir, named := t.TempDir(), filepath.Join(t.TempDir(), "named.db")
		gittest.WriteFile(t, dir, "sub/a.go", "package a\n")
		gittest.WriteFile(t, dir, "sub/.leankg/keep", "")
		gittest.WriteFile(t, dir, "leankg.yaml", "db:\n  standalone_db_path: "+named+"\n"+extra)
		if _, err := childIndex(cliBin, "")(context.Background(), dir, false); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(named); !os.IsNotExist(err) {
			t.Errorf("leankg.yaml %q chose where the dashboard's run writes: %v", extra, err)
		}
	}
}

func TestADashboardRunRunsNothingTheRepositoryNames(t *testing.T) {
	needCLI(t)
	gittest.SkipWithoutGit(t)
	isolateIndex(t)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	dir, mark := t.TempDir(), filepath.Join(t.TempDir(), "ran")
	gittest.Git(t, dir, "init", "-q")
	gittest.WriteFile(t, dir, ".gitattributes", "*.go filter=y diff=x\n")
	gittest.WriteFile(t, dir, "a.go", "package a\n")
	gittest.Git(t, dir, "add", "-A")
	gittest.Git(t, dir, "commit", "-qm", "one")
	gittest.WriteFile(t, dir, "a.go", "package b\n")
	for _, k := range []string{"core.fsmonitor", "filter.y.clean", "filter.y.smudge", "filter.y.process", "diff.x.textconv", "lfs.extension.x.clean", "lfs.extension.x.smudge"} {
		gittest.Git(t, dir, "config", k, "touch '"+mark+"'; cat")
	}
	hooks := filepath.Join(dir, ".git", "hooks")
	for _, h := range []string{"post-index-change", "post-checkout", "pre-auto-gc", "reference-transaction"} {
		gittest.WriteFile(t, hooks, h, "#!/bin/sh\ntouch '"+mark+"'\n")
		if err := os.Chmod(filepath.Join(hooks, h), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, rebuild := range []bool{false, false, true} {
		if _, err := childIndex(cliBin, "")(context.Background(), dir, rebuild); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(mark); !os.IsNotExist(err) {
		t.Error("an index run ran a command the repository names")
	}
}

func filesIn(t *testing.T, dir string) int {
	t.Helper()
	st, err := openStore(context.Background(), dir, "", store.RO)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	n, err := st.FileCount(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// The dashboard reads the project it was started in with that project's own
// settings, so its runs write there.
func TestTheStartProjectKeepsItsOwnSettings(t *testing.T) {
	needCLI(t)
	for name, arrange := range map[string]func(dir string){
		"named database": func(dir string) {
			gittest.WriteFile(t, dir, "leankg.yaml", "db:\n  standalone_db_path: "+filepath.Join(t.TempDir(), "named.db")+"\n")
		},
		"linked .leankg": func(dir string) {
			if err := os.Symlink(t.TempDir(), filepath.Join(dir, ".leankg")); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			isolateIndex(t)
			dir := t.TempDir()
			gittest.WriteFile(t, dir, "a.go", "package a\n")
			arrange(dir)
			if err := cmdIndex(context.Background(), []string{dir}); err != nil {
				t.Fatal(err)
			}
			gittest.WriteFile(t, dir, "b.go", "package a\n")
			if _, err := childIndex(cliBin, dir)(context.Background(), dir, false); err != nil {
				t.Fatal(err)
			}
			if n := filesIn(t, dir); n != 2 {
				t.Errorf("the project's own store holds %d files", n)
			}
		})
	}
}

func TestAProjectIndexedFromThePageCannotMoveItsStore(t *testing.T) {
	needCLI(t)
	for _, trust := range []string{"", "1"} {
		isolateIndex(t)
		t.Setenv(setupcfg.TrustRepoEnv, trust)
		dir, named := t.TempDir(), filepath.Join(t.TempDir(), "named.db")
		run := childIndex(cliBin, t.TempDir())
		gittest.WriteFile(t, dir, "a.go", "package a\n")
		if _, err := run(context.Background(), dir, false); err != nil {
			t.Fatal(err)
		}
		gittest.WriteFile(t, dir, "leankg.yaml", "db:\n  standalone_db_path: "+named+"\n")
		gittest.WriteFile(t, dir, "b.go", "package a\n")
		if _, err := run(context.Background(), dir, false); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(named); !os.IsNotExist(err) {
			t.Errorf("trust %q: the repository moved the store: %v", trust, err)
		}
	}
}

// An operator who trusts repositories lets their runs use what they name.
func TestATrustingOperatorsRunMayRunRepositoryTools(t *testing.T) {
	isolateIndex(t)
	t.Setenv(setupcfg.TrustRepoEnv, "1")
	t.Setenv(setupcfg.NoRepoExecEnv, "")
	free := fakeLeankg(t, `[ -z "$LEANKG_NO_REPO_EXEC" ] || exit 9`)
	if _, err := childIndex(free, "")(context.Background(), t.TempDir(), false); err != nil {
		t.Error(err)
	}
}

const serverHelperEnv = "LEANKG_TEST_SERVER_HELPER"

// TestHelperServer stands in for the dashboard server: it only starts a run.
func TestHelperServer(t *testing.T) {
	spec := os.Getenv(serverHelperEnv)
	if spec == "" {
		t.Skip("helper process")
	}
	bin, dir, _ := strings.Cut(spec, "\n")
	_, _ = childIndex(bin, "")(context.Background(), dir, false)
}

// until polls ok, which must become true.
func until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(60 * time.Second); !ok(); time.Sleep(2 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("timed out: " + what)
		}
	}
}

func TestAKilledServerEndsItsIndexRun(t *testing.T) {
	needCLI(t)
	isolateIndex(t)
	dir := t.TempDir()
	for d := range 300 {
		for f := range 4 {
			gittest.WriteFile(t, dir, fmt.Sprintf("p%03d/f%d.go", d, f), fmt.Sprintf("package p%d\n\nfunc F%d() {}\n", d, f))
		}
	}
	server := exec.Command(os.Args[0], "-test.short", "-test.run=^TestHelperServer$")
	server.Env = append(os.Environ(), serverHelperEnv+"="+cliBin+"\n"+dir, "TMPDIR="+t.TempDir())
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = server.Process.Kill() }()
	child := 0
	until(t, "the child did not start", func() bool {
		out, _ := exec.Command("pgrep", "-P", strconv.Itoa(server.Process.Pid)).Output()
		child, _ = strconv.Atoi(strings.TrimSpace(string(out)))
		return child > 0
	})
	defer func() { _ = syscall.Kill(child, syscall.SIGKILL) }()
	until(t, "the run did not begin", func() bool {
		probe := store.NewProbe(store.EngineSQLite)
		defer probe.Close()
		st, done, err := probe.Store(context.Background(), dir, "")
		if err != nil || st == nil {
			return false
		}
		defer done()
		begun, _ := store.IndexIncomplete(context.Background(), st)
		return begun
	})
	// Held while the server dies, so that the run cannot end first.
	if err := syscall.Kill(child, syscall.SIGSTOP); err != nil {
		t.Fatal(err)
	}
	if err := server.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = server.Wait()
	if err := syscall.Kill(child, syscall.SIGCONT); err != nil {
		t.Fatal(err)
	}
	until(t, "the child outlived the server", func() bool { return syscall.Kill(child, 0) != nil })
	st, err := openStore(context.Background(), dir, "", store.RO)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	incomplete, err := store.IndexIncomplete(context.Background(), st)
	if err != nil || !incomplete {
		t.Errorf("incomplete = %v, %v", incomplete, err)
	}
}
