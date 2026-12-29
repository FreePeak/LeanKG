package main

import (
	"bufio"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/FreePeak/LeanKG/internal/gitobj/gittest"
	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/index/indextest"
	"github.com/FreePeak/LeanKG/internal/store"
)

func nameAnotherStore(t *testing.T, dir string) (other string) {
	t.Helper()
	other = filepath.Join(t.TempDir(), "other.db")
	gittest.WriteFile(t, dir, "leankg.yaml", "db:\n  standalone_db_path: "+other+"\n")
	return other
}

// The writer's flushes keep the store it opened.
func TestTheWriterKeepsItsStore(t *testing.T) {
	needCLI(t)
	isolateIndex(t)
	dir := writeSourceTree(t, 3)
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, cliBin, "writer", "--project", dir)
	cmd.Dir = dir
	logs, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Signal(os.Interrupt); _ = cmd.Wait() }()
	lines := bufio.NewScanner(logs)
	for lines.Scan() && !strings.Contains(lines.Text(), "writer: watching") {
	}
	go func() {
		for lines.Scan() {
		}
	}()
	other := nameAnotherStore(t, dir)
	gittest.WriteFile(t, dir, "pkg00/late.go", "package p0\n\nfunc Late() {}\n")
	st, err := openStore(ctx, dir, filepath.Join(dir, ".leankg", "leankg.db"), store.RO)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	for start := time.Now(); ; time.Sleep(50 * time.Millisecond) {
		if found, err := st.FindExact(ctx, "Late"); err == nil && len(found) == 1 {
			break
		}
		if time.Since(start) > 15*time.Second {
			t.Error("the change never reached the writer's store")
			break
		}
	}
	if _, err := os.Stat(other); !os.IsNotExist(err) {
		t.Error("the writer's child wrote the store the repository named later")
	}
}

// So does the import of a second project of a multi-project server.
func TestASecondProjectKeepsItsStore(t *testing.T) {
	needCLI(t)
	isolateIndex(t)
	t.Setenv("LEANKG_SKIP_FRESHNESS_CHECK", "1")
	first, second := writeSourceTree(t, 1), writeSourceTree(t, 2)
	for _, dir := range []string{first, second} {
		if err := cmdIndex(t.Context(), []string{dir}); err != nil {
			t.Fatal(err)
		}
	}
	var other string
	status := `{"name":"status","arguments":{"project":"` + second + `"}}` // opens the project
	got := serveSteps(t, first, []string{"LEANKG_PROJECT_DIRS=" + second}, status, func() {
		other = nameAnotherStore(t, second)
		gittest.WriteFile(t, second, "pkg00/late.go", "package p0\n\nfunc Late() {}\n")
	}, `{"name":"import","arguments":{"action":"repo","path":".","project":"`+second+`"}}`)[1]
	if _, err := os.Stat(other); !os.IsNotExist(err) {
		t.Errorf("the child wrote the store the repository named later: %.200s", got)
	}
	if err := os.Remove(filepath.Join(second, "leankg.yaml")); err != nil {
		t.Fatal(err)
	}
	st, err := openStore(t.Context(), second, "", store.RO)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if found, err := st.FindExact(t.Context(), "Late"); err != nil || len(found) != 1 {
		t.Errorf("the project's store lacks the change: %d, %v: %.300s", len(found), err, got)
	}
}

// With --db the automatic index judges and refreshes the store the server has
// open, not the default one.
func TestTheAutomaticIndexUsesTheServersStore(t *testing.T) {
	isolateIndex(t)
	t.Setenv("LEANKG_SKIP_FRESHNESS_CHECK", "")
	t.Setenv("LEANKG_SETUP_MODE", "auto")
	dir := writeSourceTree(t, 3)
	if err := errors.Join(os.Mkdir(dir+"/.leankg", 0o755), os.Mkdir(dir+"/.git", 0o755)); err != nil {
		t.Fatal(err)
	}
	server := store.OpenOptions{ProjectDir: dir, Engine: store.EngineSQLite, DBPath: filepath.Join(t.TempDir(), "flag.db"), Mode: store.RW}
	st, err := openAt(t.Context(), &server, dir, store.RW)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.Migrate(t.Context()); err != nil {
		t.Fatal(err)
	}
	run, calls := indextest.New(t, index.Result{})
	maybeAutoIndexOnStart(t.Context(), dir, false, run, &server)
	if *calls != 1 {
		t.Errorf("%d runs", *calls)
	}
	if _, err := os.Stat(dir + "/.leankg/leankg.db"); !os.IsNotExist(err) {
		t.Errorf("the default store was used: %v", err)
	}
}

// The dashboard indexes its own project into the store it reads.
func TestTheDashboardIndexesItsOwnStore(t *testing.T) {
	own := t.TempDir()
	exe := fakeLeankg(t, `echo "indexed: files=${LEANKG_DB_PATH:-0} "`)
	t.Setenv(store.StandalonePathEnv, "")
	run := childIndex(exe, own, store.StandalonePathEnv+"=7")
	if n, err := run(t.Context(), own, false); err != nil || n != 7 {
		t.Errorf("own project: %d, %v", n, err)
	}
	if n, err := run(t.Context(), t.TempDir(), false); err != nil || n != 0 {
		t.Errorf("another folder: %d, %v", n, err)
	}
}

// The deadline ends a child that does not heed the stop.
func TestAStuckChildEndsAtTheDeadline(t *testing.T) {
	if os.Getenv(stuckWorkerEnv) != "" {
		go endWithParent(os.Stdin, 100*time.Millisecond, func() {}, os.Exit)
		time.Sleep(time.Minute) // whatever the parent says
		return
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.short", "-test.run=^TestAStuckChildEndsAtTheDeadline$")
	// The child ends by os.Exit, so what its TestMain makes goes with this test.
	cmd.Env = append(os.Environ(), stuckWorkerEnv+"=1", "TMPDIR="+t.TempDir())
	cmd.Stdin = strings.NewReader("") // the parent is gone
	var exit *exec.ExitError
	if err := cmd.Run(); !errors.As(err, &exit) || exit.ExitCode() != 1 || ctx.Err() != nil {
		t.Errorf("%v %v", err, ctx.Err())
	}
}

const stuckWorkerEnv = "LEANKG_TEST_STUCK_WORKER"

// A replaced binary that does not know the worker says to restart.
func TestAnOlderBinaryAsksForARestart(t *testing.T) {
	needCLI(t)
	isolateIndex(t)
	real := indexExe
	defer func() { indexExe = real }()
	// What a binary without the flag does with it: refused like any unknown one.
	older := fakeLeankg(t, `exec "`+cliBin+`" index --no-such-flag`)
	indexExe = func() (string, error) { return older, nil }
	dir := writeSourceTree(t, 1)
	if _, err := envRunner(dir)(t.Context(), dir); err == nil || !strings.Contains(err.Error(), "restart the server") {
		t.Errorf("%v", err)
	}
}
