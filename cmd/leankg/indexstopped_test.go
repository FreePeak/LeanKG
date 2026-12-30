package main

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/leankghome"
	"github.com/FreePeak/LeanKG/internal/store"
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
	status := func() (string, error) {
		out, err := exec.CommandContext(ctx, cliBin, "status", "--project", dir).CombinedOutput()
		return string(out), err
	}
	// The ceiling ends the run at any moment. Before the store has its tables,
	// status refuses it and says why; later it answers and says why.
	got, err := status()
	want := []string{"more than 1 MB of memory", "LEANKG_INDEX_MAX_MB", "leankg index"}
	var refused *exec.ExitError
	switch {
	case err == nil:
		want = append(want, `"last_index_run"`)
	case errors.As(err, &refused) && refused.ExitCode() == 1:
		want = append(want, "has no tables yet")
	default:
		t.Fatalf("status: %v\n%s", err, got)
	}
	for _, want := range want {
		if !strings.Contains(got, want) {
			t.Errorf("status misses %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, `"freshness": "fresh"`) || strings.Contains(got, "older leankg") {
		t.Errorf("status calls a stopped run fresh or its store older:\n%s", got)
	}
	if err := cmdIndex(ctx, []string{"--no-embed", dir}); err != nil {
		t.Fatal(err)
	}
	if got, err := status(); err != nil || strings.Contains(got, `"last_index_run"`) {
		t.Errorf("a finished run left the reason: %v\n%s", err, got)
	}
}

// A run can be ended before its store is open: another writer holds it here, so
// the run cannot get further than opening it. The reason is kept all the same.
func TestStatusSaysWhyARunStoppedBeforeItOpenedTheStore(t *testing.T) {
	needCLI(t)
	isolateIndex(t)
	ctx := context.Background()
	for _, verb := range [][]string{{"index", "--no-embed"}, {"refresh", "--project"}} {
		t.Run(verb[0], func(t *testing.T) { stopBeforeTheStoreIsOpen(ctx, t, verb) })
	}
}

// stopBeforeTheStoreIsOpen runs verb, whose last argument is the project, over
// the ceiling and asks status.
func stopBeforeTheStoreIsOpen(ctx context.Context, t *testing.T, verb []string) {
	t.Helper()
	dir := writeSourceTree(t, 1)
	// A store with no schema yet: the run has to write before it can use it.
	if err := leankghome.PrepareDatabase(store.SQLitePath(dir)); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", "file:"+store.SQLitePath(dir)+"?_txlock=exclusive")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	writer, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = writer.Rollback() }()
	run := exec.CommandContext(ctx, cliBin, append(verb, dir)...)
	run.Env = append(os.Environ(), "LEANKG_INDEX_MAX_MB=1")
	out, err := run.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "more than 1 MB of memory") {
		t.Fatalf("the run was not ended for memory: %v\n%s", err, out)
	}
	if err := writer.Rollback(); err != nil {
		t.Fatal(err)
	}
	// No tables yet, so status fails, and the failure says why.
	status := exec.CommandContext(ctx, cliBin, "status", "--project", dir)
	got, err := status.CombinedOutput()
	if err == nil || !strings.Contains(string(got), "more than 1 MB of memory") {
		t.Errorf("status does not say why the run stopped: %v\n%s", err, got)
	}
}
