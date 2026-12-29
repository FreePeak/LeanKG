package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/index/indextest"
	"github.com/FreePeak/LeanKG/internal/store"
)

const (
	importCall = `{"name":"import","arguments":{"action":"repo","path":"."}}`
	statusCall = `{"name":"status","arguments":{}}`
)

// serveSteps runs one `serve --stdio` of dir: a string step is a tool call,
// whose answer is returned, a func step runs between calls.
func serveSteps(t *testing.T, dir string, env []string, steps ...any) (answers []string) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	cmd := exec.CommandContext(ctx, cliBin, "serve", "--stdio", "--project", dir)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stdin.Close(); _ = cmd.Wait() }()
	out := bufio.NewReader(stdout)
	call := func(id int, method, params string) string {
		if _, err := fmt.Fprintf(stdin, `{"jsonrpc":"2.0","id":%d,"method":%q,"params":%s}`+"\n", id, method, params); err != nil {
			t.Fatalf("write: %v", err)
		}
		for {
			line, err := out.ReadString('\n')
			if strings.Contains(line, fmt.Sprintf(`"id":%d`, id)) {
				return line
			}
			if err != nil {
				t.Fatalf("the server ended before answer %d: %v", id, err)
			}
		}
	}
	call(1, "initialize", `{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"0"}}`)
	_, _ = io.WriteString(stdin, `{"jsonrpc":"2.0","method":"notifications/initialized"}`+"\n")
	for i, step := range steps {
		switch step := step.(type) {
		case string:
			answers = append(answers, call(i+2, "tools/call", step))
		case func():
			step()
		}
	}
	return answers
}

// An import that runs away ends a child and not the server.
func TestAServerImportsInAChildWithAMemoryCeiling(t *testing.T) {
	needCLI(t)
	isolateIndex(t)
	t.Setenv("LEANKG_SKIP_FRESHNESS_CHECK", "1")
	dir := writeSourceTree(t, 1500)
	if err := os.Mkdir(dir+"/.git", 0o755); err != nil {
		t.Fatal(err)
	}
	got := serveSteps(t, dir, []string{"LEANKG_INDEX_MAX_MB=1"}, importCall, statusCall)
	over, status := got[0], got[1]
	if !strings.Contains(over, "needed more than 1 MB of memory") {
		t.Errorf("import over the ceiling answered %.400s", over)
	}
	if status == "" {
		t.Error("the server did not answer after it")
	}
	got = serveSteps(t, dir, nil, importCall, statusCall)
	done, status := got[0], got[1]
	for _, want := range []string{`files`, `1500`} {
		if !strings.Contains(done, want) {
			t.Errorf("import answered without %q: %.400s", want, done)
		}
	}
	if !strings.Contains(status, "1500") {
		t.Errorf("the server does not see what its child wrote: %.600s", status)
	}
}

// The automatic index of serve and its setup pipeline extract through the
// runner they are given.
func TestServeRunsExtractThroughTheirRunner(t *testing.T) {
	isolateIndex(t)
	t.Setenv("LEANKG_SKIP_FRESHNESS_CHECK", "")
	dir := writeSourceTree(t, 3)
	if err := errors.Join(os.Mkdir(dir+"/.leankg", 0o755), os.Mkdir(dir+"/.git", 0o755)); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LEANKG_SETUP_MODE", "auto")
	st, err := openStore(t.Context(), dir, "", store.RW)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.Migrate(t.Context()); err != nil {
		t.Fatal(err)
	}
	run, calls := indextest.New(t, index.Result{})
	maybeAutoIndexOnStart(t.Context(), dir, false, run)
	if *calls != 1 {
		t.Errorf("auto-index: %d runs", *calls)
	}
	stages := cliStages{out: io.Discard, runner: func(string) index.Runner { return run }}
	if n, err := stages.IndexOne(t.Context(), dir, "", false); err != nil || n != 0 || *calls != 2 {
		t.Errorf("setup: %d elements extracted here, %d runs, %v", n, *calls, err)
	}
}
