package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/maintain"
	"github.com/FreePeak/LeanKG/internal/store"
)

// sweepLockWait is how long gc and vacuum wait for an index run before they
// give up. Tests set it to zero.
var sweepLockWait = index.LockWait

// lockForSweep takes the index lock of the project whose rows verb deletes.
func lockForSweep(ctx context.Context, verb, project string) (func(), error) {
	unlock, err := maintain.LockDir(ctx, project, sweepLockWait)
	if err != nil {
		return nil, verbFatal(fmt.Errorf("%s: another index or maintenance pass of this project is still running, retry when it finishes: %w", verb, err))
	}
	return unlock, nil
}

// cmdGC purges orphaned relationship edges — the repair `doctor --deep`
// names for the documented reconcile ceiling: Store.DeleteByFile removes
// edges SOURCED by a file's elements, but edges pointing INTO a deleted file
// from other files survive until those sources are re-indexed, which
// incremental index never revisits (internal/index package doc). A mass
// deletion (the v4.10.1 hygiene sweep) therefore leaves dangling edges that
// break graph traversals until gc runs.
func cmdGC(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("gc", flag.ContinueOnError)
	project := fs.String("project", ".", "project directory whose store is purged (default cwd)")
	engine := fs.String("engine", "", "storage engine: sqlite|postgres (default: LEANKG_DB_ENGINE, else sqlite)")
	// --keep-model names the collection to KEEP; every other collection is
	// dropped. Without it every collection is kept (the pre-existing
	// behavior). The live collection is the one the query path searches —
	// the embedder's model id.
	var keepModels stringList
	fs.Var(&keepModels, "keep-model", "model id to keep (repeatable); without it every collection is kept")
	positional, err := parseInterspersed("gc", fs, args, 1)
	if err != nil {
		return err
	}
	if len(positional) == 1 {
		*project = positional[0]
	}
	st, err := openStoreWith(ctx, *project, *engine, "", store.RW)
	if err != nil {
		return verbFatal(fmt.Errorf("gc: open store: %w", err))
	}
	defer st.Close()
	if err := st.Migrate(ctx); err != nil {
		return verbFatal(fmt.Errorf("gc: migrate: %w", err))
	}
	unlock, err := lockForSweep(ctx, "gc", *project)
	if err != nil {
		return err
	}
	defer unlock()
	n, err := st.DeleteOrphanRelationships(ctx)
	if err != nil {
		return verbFatal(fmt.Errorf("gc: %w", err))
	}
	v, err := st.DeleteOrphanVectors(ctx)
	if err != nil {
		return verbFatal(fmt.Errorf("gc: vectors: %w", err))
	}
	var stale store.StaleStampSweep
	if len(keepModels) > 0 {
		stale, err = st.DeleteStaleStamps(ctx, keepModels)
		if err != nil {
			return verbFatal(fmt.Errorf("gc: stale stamps: %w", err))
		}
	}
	if n > 0 || v > 0 || !stale.Empty() {
		// Same contract as every other CLI writer (index/pull/summarize):
		// the purge bumped the watermark, and the freshness comparison reads
		// the inventory snapshot — without this refresh a just-gc'd project
		// sits at possibly_stale until some later write (the bug #401's own
		// live run exposed: fleet leg read "leankg: current, possibly_stale").
		if _, ierr := store.RefreshInventory(ctx, st); ierr != nil {
			fmt.Fprintf(os.Stderr, "gc: inventory snapshot: %v\n", ierr)
		}
	}
	fmt.Printf("gc: purged %d orphan relationship(s), %d orphan vector(s) from %s\n", n, v, *project)
	if !stale.Empty() {
		fmt.Printf("gc: dropped %d stale collection(s) (%d vectors, %d state rows)\n",
			stale.Models, stale.Vectors, stale.State)
	}
	return nil
}

// stringList is a repeatable string flag value.
type stringList []string

func (s *stringList) String() string { return strings.Join(*s, ",") }

func (s *stringList) Set(v string) error {
	*s = append(*s, v)
	return nil
}
