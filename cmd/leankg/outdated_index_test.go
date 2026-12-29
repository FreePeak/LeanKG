package main

import (
	"context"
	"errors"
	"io"
	"testing"

	"github.com/FreePeak/LeanKG/internal/gitobj/gittest"
	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/store"
)

// A store of another extractor version is rebuilt by the start of a server and
// by `leankg index`, though nothing changed in git, and stays outdated while a
// rebuild is cut short.
func TestIndexOfAnotherVersionIsRebuilt(t *testing.T) {
	gittest.SkipWithoutGit(t)
	ctx := context.Background()
	dir := writeSourceTree(t, 40)
	gittest.Git(t, dir, "init", "-q")
	gittest.Git(t, dir, "add", ".")
	gittest.Git(t, dir, "commit", "-q", "-m", "init")
	run := func(ctx context.Context) error { return runIndex(ctx, io.Discard, "", dir, "", "", "") }
	if err := run(ctx); err != nil {
		t.Fatal(err)
	}
	// check writes version, when given, and says whether the store is outdated.
	check := func(version string) (bool, string) {
		st, err := openStore(ctx, dir, "", store.RW)
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()
		if version != "" {
			if err := st.KVSet(ctx, "index", "extractor_version", version); err != nil {
				t.Fatal(err)
			}
		}
		old, err := index.Outdated(ctx, st)
		if err != nil {
			t.Fatal(err)
		}
		cursor, _, err := st.KVGet(ctx, "index", "reextract_cursor")
		if err != nil {
			t.Fatal(err)
		}
		return old, cursor
	}

	check("41")
	maybeAutoIndexOnStart(ctx, dir, false, nil)
	if old, _ := check(""); old {
		t.Error("the start of a server left the store outdated")
	}

	check("41")
	spent := make(chan struct{})
	close(spent) // the run stops after its first directory
	if err := run(index.WithBudget(ctx, spent)); !errors.Is(err, index.ErrBudget) {
		t.Fatalf("cut rebuild: %v", err)
	}
	if old, cursor := check(""); !old || cursor == "" {
		t.Errorf("cut rebuild: outdated %v, cursor %q", old, cursor)
	}
	if err := run(ctx); err != nil {
		t.Fatal(err)
	}
	if old, _ := check(""); old {
		t.Error("leankg index left the store outdated")
	}
}
