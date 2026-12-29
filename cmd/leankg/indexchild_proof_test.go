package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/FreePeak/LeanKG/internal/core"
	"github.com/FreePeak/LeanKG/internal/gitobj/gittest"
	"github.com/FreePeak/LeanKG/internal/store"
	"github.com/FreePeak/LeanKG/internal/watch"
)

// Two imports and the watcher share one store through their children.
func TestImportsAndTheWatcherRunTogether(t *testing.T) {
	needCLI(t)
	isolateIndex(t)
	dir := writeSourceTree(t, 300)
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	st, err := openStore(ctx, dir, "", store.RW)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	run := childRunner(store.OpenOptions{ProjectDir: dir, Mode: store.RW}.Pinned(st))
	e := core.New(st, core.Options{ProjectDir: dir, Index: run})
	defer e.Close()
	imports := func() {
		var wg sync.WaitGroup
		for range 2 {
			wg.Go(func() {
				if _, err := e.Import(ctx, core.ImportRequest{Action: "repo", Path: "."}); err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
	}
	imports()
	w, err := watch.Start(ctx, st, dir, watch.Options{Index: run, Debounce: 50 * time.Millisecond, Reconcile: -1})
	if err != nil {
		t.Fatal(err)
	}
	defer w.Stop()
	for i := range 3 {
		gittest.WriteFile(t, dir, fmt.Sprintf("pkg00/late%d.go", i), fmt.Sprintf("package p0\n\nfunc Late%d() {}\n", i))
		imports()
	}
	for i := range 3 {
		name := fmt.Sprintf("Late%d", i)
		for {
			found, err := st.FindExact(ctx, name)
			if err == nil && len(found) == 1 {
				break
			}
			if ctx.Err() != nil {
				t.Fatalf("%s: %d found, %v", name, len(found), err)
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
}

// A server killed during a run leaves no child behind.
func TestAKilledServerLeavesNoChild(t *testing.T) {
	needCLI(t)
	isolateIndex(t)
	t.Setenv("LEANKG_SKIP_FRESHNESS_CHECK", "1")
	dir := writeSourceTree(t, 8000)
	cmd := exec.CommandContext(t.Context(), cliBin, "serve", "--stdio", "--project", dir)
	cmd.Dir = dir
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stdout = io.Discard
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	for _, msg := range []string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"0"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"import","arguments":{"action":"repo","path":"."}}}`,
	} {
		if _, err := io.WriteString(stdin, msg+"\n"); err != nil {
			t.Fatal(err)
		}
	}
	child := 0
	for start := time.Now(); child == 0; time.Sleep(10 * time.Millisecond) {
		out, _ := exec.CommandContext(t.Context(), "pgrep", "-P", strconv.Itoa(cmd.Process.Pid), "-f", "index --worker").Output()
		if f := strings.Fields(string(out)); len(f) > 0 {
			child, _ = strconv.Atoi(f[0])
		} else if time.Since(start) > 20*time.Second {
			t.Fatal("no child appeared")
		}
	}
	time.Sleep(200 * time.Millisecond) // into the run
	if err := syscall.Kill(child, 0); err != nil {
		t.Fatalf("the child ended before the kill: %v", err)
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	killed := time.Now()
	for syscall.Kill(child, 0) == nil {
		if time.Since(killed) > stopGrace+5*time.Second {
			_ = syscall.Kill(child, syscall.SIGKILL)
			t.Fatalf("child %d outlived its server", child)
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Logf("child %d gone %s after its server", child, time.Since(killed).Round(10*time.Millisecond))
}

// Through the child, a hostile repository runs nothing and writes nowhere else.
func TestAHostileRepositoryThroughTheChild(t *testing.T) {
	needCLI(t)
	gittest.SkipWithoutGit(t)
	for _, linked := range []bool{false, true} {
		t.Run(fmt.Sprintf("linked=%t", linked), func(t *testing.T) {
			isolateIndex(t)
			t.Setenv(store.StoreLayoutEnv, "")
			t.Setenv("LEANKG_SKIP_FRESHNESS_CHECK", "1")
			dir, out, marks := t.TempDir(), t.TempDir(), t.TempDir()
			gittest.WriteFile(t, dir, "a.go", "package a\n\nfunc A() {}\n")
			gittest.WriteFile(t, dir, ".gitattributes", "*.go filter=evil diff=evil\n")
			gittest.WriteFile(t, dir, "leankg.yaml", "project:\n  root: "+out+"\ndb:\n  standalone_db_path: "+out+"/named.db\n")
			gittest.Git(t, dir, "init", "-q")
			gittest.Git(t, dir, "add", ".")
			gittest.Git(t, dir, "commit", "-qm", "init")
			if linked {
				if err := os.Symlink(out, filepath.Join(dir, ".leankg")); err != nil {
					t.Fatal(err)
				}
			}
			for key, name := range map[string]string{"core.fsmonitor": "fsmonitor", "filter.evil.clean": "clean",
				"filter.evil.smudge": "smudge", "filter.evil.process": "process", "diff.evil.textconv": "textconv"} {
				gittest.Git(t, dir, "config", key, "touch "+filepath.Join(marks, name))
			}
			gittest.WriteFile(t, dir, "a.go", "package a\n\nfunc A() {}\n\nfunc Changed() {}\n")
			got := serveSteps(t, dir, []string{"LEANKG_NO_REPO_EXEC=1"}, importCall)[0]
			for name, where := range map[string]string{"ran": marks, "was written outside": out} {
				if found, err := os.ReadDir(where); err != nil || len(found) > 0 {
					t.Errorf("something %s: %v %v", name, found, err)
				}
			}
			t.Logf("import answered %.220s", got)
			if !linked { // the control: these settings do run when git may
				gittest.Git(t, dir, "status")
				if found, err := os.ReadDir(marks); err != nil || len(found) == 0 {
					t.Errorf("the hostile settings never run, so this test proves nothing: %v", err)
				}
			}
		})
	}
}
