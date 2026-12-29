package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/FreePeak/LeanKG/internal/flock"
	"github.com/FreePeak/LeanKG/internal/gitobj/gittest"
	"github.com/FreePeak/LeanKG/internal/store"
)

// staleRepo is an indexed git repository with one newer commit: every third
// package changes, and the other packages keep their calls into them. The
// commit is dated an hour ahead, so the auto-index time gate reads stale
// whatever second the test runs in.
func staleRepo(t *testing.T) string {
	t.Helper()
	gittest.SkipWithoutGit(t)
	const pkgs = 30
	dir := t.TempDir()
	lib := func(i int, extra string) {
		gittest.WriteFile(t, dir, fmt.Sprintf("lib%02d/lib.go", i),
			fmt.Sprintf("package lib%02d\n\nfunc Old() {}\n%s", i, extra))
	}
	gittest.WriteFile(t, dir, "go.mod", "module ex.test/m\n\ngo 1.22\n")
	for i := range pkgs {
		lib(i, "")
		gittest.WriteFile(t, dir, fmt.Sprintf("use%02d/use.go", i),
			fmt.Sprintf("package use%02d\n\nimport \"ex.test/m/lib%02d\"\n\nfunc Use() { lib%02d.Old() }\n", i, i, i))
	}
	gittest.Git(t, dir, "init", "-q")
	gittest.Git(t, dir, "add", ".")
	gittest.Git(t, dir, "commit", "-q", "-m", "v1")
	if err := runIndex(context.Background(), io.Discard, "", dir, "", "", ""); err != nil {
		t.Fatal(err)
	}
	for i := range pkgs {
		lib(i, "\nfunc New() { Old() }\n")
	}
	t.Setenv("GIT_COMMITTER_DATE", strconv.FormatInt(time.Now().Add(time.Hour).Unix(), 10)+" +0000")
	gittest.Git(t, dir, "commit", "-q", "-a", "-m", "v2")
	return dir
}

// graphCounts is the stored element and relationship totals of dir's store.
func graphCounts(t *testing.T, dir string) [2]int {
	t.Helper()
	ctx := context.Background()
	st, err := openStore(ctx, dir, "", store.RO)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	els, err := st.ElementCount(ctx)
	if err != nil {
		t.Fatal(err)
	}
	rels, err := st.RelationshipCount(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return [2]int{els, rels}
}

// captureLog collects the process log for the duration of the test.
func captureLog(t *testing.T) *lockedBuffer {
	t.Helper()
	buf := &lockedBuffer{}
	prev := log.Writer()
	log.SetOutput(buf)
	t.Cleanup(func() { log.SetOutput(prev) })
	return buf
}

// Another process holds the index lock: start-up auto-index skips without
// waiting, says so once, and leaves the store alone.
func TestAutoIndexSkipsWhileIndexLockHeld(t *testing.T) {
	dir := staleRepo(t)
	before := graphCounts(t, dir)
	unlock, err := flock.TryLock(filepath.Join(dir, ".leankg", "index.lock"))
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	logs := captureLog(t)

	maybeAutoIndexOnStart(context.Background(), dir, false, nil)

	if got := graphCounts(t, dir); got != before {
		t.Fatalf("auto-index wrote while the lock was held: %v -> %v", before, got)
	}
	if n := strings.Count(logs.String(), "another index of this store is running"); n != 1 {
		t.Fatalf("want one skip line, got %d:\n%s", n, logs)
	}
}

// Six servers start at once on one stale store: the graph ends as one index run
// leaves it, and none of them fails.
func TestConcurrentAutoIndexMatchesSingleRun(t *testing.T) {
	single := staleRepo(t)
	if err := runIndex(context.Background(), io.Discard, "", single, "", "", ""); err != nil {
		t.Fatal(err)
	}
	want := graphCounts(t, single)

	dir := staleRepo(t)
	logs := captureLog(t)
	var wg sync.WaitGroup
	for range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			maybeAutoIndexOnStart(context.Background(), dir, false, nil)
		}()
	}
	wg.Wait()

	if strings.Contains(logs.String(), "failed") {
		t.Errorf("a concurrent auto-index failed:\n%s", logs)
	}
	if got := graphCounts(t, dir); got != want {
		t.Fatalf("elements, relationships = %v, single run gives %v", got, want)
	}
}

// A second server that starts after the holder finished does not repeat the
// run, even when the commit time alone still reads as newer than the store.
func TestAutoIndexSkipsAStoreThatMirrorsHead(t *testing.T) {
	dir := staleRepo(t)
	maybeAutoIndexOnStart(context.Background(), dir, false, nil)
	logs := captureLog(t)

	maybeAutoIndexOnStart(context.Background(), dir, false, nil)

	if !strings.Contains(logs.String(), "skipped_fresh") {
		t.Fatalf("want skipped_fresh:\n%s", logs)
	}
}

// Under --stdio stdout is the MCP stream: a start-up auto-index of a stale store
// puts nothing but JSON-RPC there.
func TestStdioStartOnStaleStoreWritesOnlyJSONRPCToStdout(t *testing.T) {
	bin := cliBinary(t)
	dir := staleRepo(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "serve", "--stdio", "--project", dir)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "HOME="+t.TempDir())
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	var out []string
	indexed := make(chan struct{})
	var once sync.Once
	var wg sync.WaitGroup
	scan := func(r io.Reader, keep bool) {
		defer wg.Done()
		s := bufio.NewScanner(r)
		s.Buffer(make([]byte, 1<<20), 1<<20)
		for s.Scan() {
			if keep {
				out = append(out, s.Text())
			}
			// The last line of the run's summary.
			if strings.HasPrefix(s.Text(), "next: leankg install") {
				once.Do(func() { close(indexed) })
			}
		}
	}
	wg.Add(2)
	go scan(stdout, true)
	go scan(stderr, false)
	fmt.Fprintln(stdin, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"0"}}}`)
	select {
	case <-indexed:
	case <-ctx.Done():
		t.Fatal("auto-index did not finish")
	}
	_ = stdin.Close()
	wg.Wait()
	_ = cmd.Wait()
	if len(out) == 0 {
		t.Fatal("no initialize response on stdout")
	}
	for _, line := range out {
		var msg struct {
			JSONRPC string `json:"jsonrpc"`
		}
		if json.Unmarshal([]byte(line), &msg) != nil || msg.JSONRPC != "2.0" {
			t.Errorf("stdout line is not JSON-RPC: %q", line)
		}
	}
}
