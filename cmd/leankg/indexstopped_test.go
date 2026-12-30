package main

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// An index run ended for memory leaves its reason, status says it, and a later
// run that finishes clears it.
func TestStatusSaysThatTheLastIndexRunStoppedForMemory(t *testing.T) {
	needCLI(t)
	isolateIndex(t)
	ctx := context.Background()
	dir := writeSourceTree(t, 3000)
	run := exec.CommandContext(ctx, cliBin, "index", "--no-embed", dir)
	run.Env = append(os.Environ(), "LEANKG_INDEX_MAX_MB=1")
	out, err := run.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "more than 1 MB of memory") {
		t.Fatalf("the run was not ended for memory: %v\n%s", err, out)
	}
	status := func() string {
		t.Helper()
		out, err := printed(t, func() error { return cmdStatus(ctx, []string{"--project", dir}) })
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	got := status()
	for _, want := range []string{`"last_index_run"`, "more than 1 MB of memory", "LEANKG_INDEX_MAX_MB", "leankg index"} {
		if !strings.Contains(got, want) {
			t.Errorf("status misses %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, `"freshness": "fresh"`) {
		t.Errorf("status calls a stopped run fresh:\n%s", got)
	}
	if err := cmdIndex(ctx, []string{"--no-embed", dir}); err != nil {
		t.Fatal(err)
	}
	if got := status(); strings.Contains(got, `"last_index_run"`) {
		t.Errorf("a finished run left the reason:\n%s", got)
	}
}
