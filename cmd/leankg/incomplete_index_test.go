package main

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/gitobj/gittest"
	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/store"
)

// freshness is the label status gives dir's store, after the inventory snapshot
// any other writer may refresh.
func freshness(t *testing.T, dir string) string {
	t.Helper()
	ctx := context.Background()
	st, err := openStore(ctx, dir, "", store.RW)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := store.RefreshInventory(ctx, st); err != nil {
		t.Fatal(err)
	}
	n, err := st.ElementCount(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return store.Freshness(ctx, st, n)
}

// A first index that stops part-way records no HEAD: the store must not read as
// fresh, and the next start finishes it.
func TestAutoIndexResumesAnInterruptedFirstIndex(t *testing.T) {
	gittest.SkipWithoutGit(t)
	ctx := context.Background()
	repo := func() string {
		dir := writeSourceTree(t, 40)
		gittest.Git(t, dir, "init", "-q")
		gittest.Git(t, dir, "add", ".")
		gittest.Git(t, dir, "commit", "-q", "-m", "init")
		return dir
	}
	full := repo()
	if err := runIndex(ctx, io.Discard, "", full, "", "", ""); err != nil {
		t.Fatal(err)
	}

	dir := repo()
	spent := make(chan struct{})
	close(spent) // the run stops after its first directory
	err := runIndex(index.WithBudget(ctx, spent), io.Discard, "", dir, "", "", "")
	if !errors.Is(err, index.ErrBudget) {
		t.Fatalf("interrupted first index: %v", err)
	}
	if got := freshness(t, dir); got != store.FreshnessPossiblyStale {
		t.Fatalf("freshness of a half-indexed store = %q", got)
	}

	maybeAutoIndexOnStart(ctx, dir, false, nil)

	if got, want := graphCounts(t, dir), graphCounts(t, full); got != want {
		t.Fatalf("after resume: elements, relationships = %v, want %v", got, want)
	}
	if got := freshness(t, dir); got != store.FreshnessFresh {
		t.Fatalf("freshness after resume = %q", got)
	}
	logs := captureLog(t)
	maybeAutoIndexOnStart(ctx, dir, false, nil)
	if !strings.Contains(logs.String(), "skipped_fresh") {
		t.Fatalf("a finished store indexed again:\n%s", logs)
	}
}

// Without git there is no HEAD to record; a finished run still reads as fresh.
func TestCompletedNonGitIndexIsFresh(t *testing.T) {
	dir := writeSourceTree(t, 3)
	for range 2 {
		if err := runIndex(context.Background(), io.Discard, "", dir, "", "", ""); err != nil {
			t.Fatal(err)
		}
		if got := freshness(t, dir); got != store.FreshnessFresh {
			t.Fatalf("freshness = %q", got)
		}
	}
}
