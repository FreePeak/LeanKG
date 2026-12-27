package main

import (
	"bufio"
	"context"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/FreePeak/LeanKG/internal/gitobj/gittest"
	"github.com/FreePeak/LeanKG/internal/store"
)

// setUpRepo is a committed project that has a .leankg directory and was never
// indexed. yaml is its leankg.yaml, none when empty.
func setUpRepo(t *testing.T, yaml string) string {
	t.Helper()
	gittest.SkipWithoutGit(t)
	dir := t.TempDir()
	gittest.WriteFile(t, dir, "go.mod", "module ex.test/m\n\ngo 1.22\n")
	gittest.WriteFile(t, dir, "lib/lib.go", "package lib\n\nfunc Old() {}\n")
	gittest.WriteFile(t, dir, "use/use.go", "package use\n\nimport \"ex.test/m/lib\"\n\nfunc Use() { lib.Old() }\n")
	gittest.WriteFile(t, dir, ".leankg/config.json", `{"embed": false, "config_version": 2}`)
	if yaml != "" {
		gittest.WriteFile(t, dir, "leankg.yaml", yaml)
	}
	gittest.Git(t, dir, "init", "-q")
	gittest.Git(t, dir, "add", ".")
	gittest.Git(t, dir, "commit", "-q", "-m", "v1")
	return dir
}

// startStdio starts a stdio server on dir and reads its log up to the line that
// says what start-up auto-index did. end stops the server.
func startStdio(ctx context.Context, bin, dir, home string) (line string, end func(), err error) {
	cmd := exec.CommandContext(ctx, bin, "serve", "--stdio", "--project", dir)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "HOME="+home)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return "", func() {}, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return "", func() {}, err
	}
	if err := cmd.Start(); err != nil {
		return "", func() {}, err
	}
	log := bufio.NewScanner(stderr)
	end = func() {
		_ = stdin.Close()
		_, _ = io.Copy(io.Discard, stderr)
		_ = cmd.Wait()
	}
	for log.Scan() {
		for _, outcome := range []string{
			"next: leankg install", // the last line of a finished run
			"auto-index on start: skipped",
			"auto-index: cannot read store state",
			"auto-index failed",
		} {
			if strings.Contains(log.Text(), outcome) {
				return log.Text(), end, nil
			}
		}
	}
	return "", end, io.ErrUnexpectedEOF
}

// A first start on an empty LeanKG home indexes the project, one server of
// several doing the work, unless a setting switches auto-index off.
func TestFirstStartOnAnEmptyHomeAutoIndexes(t *testing.T) {
	bin := cliBinary(t)
	// The shared store under LEANKG_HOME, which the suite otherwise turns off.
	t.Setenv(store.StoreLayoutEnv, "")

	// What one index run of the project stores.
	t.Setenv("LEANKG_HOME", t.TempDir())
	reference := setUpRepo(t, "")
	if err := runIndex(context.Background(), io.Discard, "", reference, "", "", ""); err != nil {
		t.Fatal(err)
	}
	indexed := graphCounts(t, reference)
	if indexed[0] == 0 || indexed[1] == 0 {
		t.Fatalf("reference run stored %v elements, relationships", indexed)
	}

	for _, tc := range []struct {
		name    string
		yaml    string
		servers int
		runs    int
		skip    string
		want    [2]int
	}{
		{name: "one server", servers: 1, runs: 1, want: indexed},
		{name: "six servers", servers: 6, runs: 1, skip: "auto-index on start: skipped", want: indexed},
		{name: "switched off", yaml: "mcp:\n  auto_index_on_start: false\n", servers: 1, skip: "skipped_disabled"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("LEANKG_HOME", t.TempDir())
			dir := setUpRepo(t, tc.yaml)
			home := t.TempDir()
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()

			lines := make([]string, tc.servers)
			ends := make([]func(), tc.servers)
			errs := make([]error, tc.servers)
			var wg sync.WaitGroup
			for i := range tc.servers {
				wg.Add(1)
				go func() {
					defer wg.Done()
					lines[i], ends[i], errs[i] = startStdio(ctx, bin, dir, home)
				}()
			}
			wg.Wait()
			// Every server stays up until all of them have reported.
			for _, end := range ends {
				end()
			}

			runs := 0
			for i, line := range lines {
				switch {
				case errs[i] != nil:
					t.Fatalf("server %d: %v", i, errs[i])
				case strings.Contains(line, "next: leankg install"):
					runs++
				case tc.skip == "" || !strings.Contains(line, tc.skip):
					t.Errorf("server %d: %s", i, line)
				}
			}
			if runs != tc.runs {
				t.Errorf("index runs = %d, want %d", runs, tc.runs)
			}
			if got := graphCounts(t, dir); got != tc.want {
				t.Errorf("elements, relationships = %v, want %v", got, tc.want)
			}
		})
	}
}
