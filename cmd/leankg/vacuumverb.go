package main

import (
	"context"
	"flag"
	"fmt"
	"os"

	"github.com/FreePeak/LeanKG/internal/maintain"
	"github.com/FreePeak/LeanKG/internal/store"
)

// cmdVacuum is the one-shot form of the maintenance pass internal/maintain
// runs on a ticker inside `leankg serve` and `leankg writer`.
//
// The periodic pass is the right answer for a long-lived server; this verb is
// for everything else — a one-shot CLI invocation, a cron entry, a CI job
// after a bulk index, or an operator who just ran `leankg gc` and wants the
// space back now instead of in an hour.
//
// --full escalates from the bounded incremental reclaim to a whole-file
// VACUUM, which returns every free page in one pass at the cost of holding the
// write lock for the whole rewrite. The default is deliberately the gentle
// one: `leankg vacuum` must be safe to run against a store a reader is
// serving.
func cmdVacuum(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("vacuum", flag.ContinueOnError)
	project := fs.String("project", ".", "project directory whose store is compacted (default cwd)")
	engine := fs.String("engine", "", "storage engine: sqlite|postgres (default: LEANKG_DB_ENGINE, else sqlite)")
	full := fs.Bool("full", false, "rewrite the whole store (whole-file VACUUM) instead of a bounded incremental reclaim")
	maxPages := fs.Int("max-pages", maintain.DefaultMaxPages, "free pages a bounded incremental pass returns (ignored by --full)")
	pageSize := fs.Int("page-size", 0, "rewrite the store with this page size (e.g. 8192): an opt-in, lossless whole-file rewrite that stops every vector row from owning a whole page (sqlite only)")
	quiet := fs.Bool("quiet", false, "print only the bytes reclaimed")
	positional, err := parseInterspersed("vacuum", fs, args, 1)
	if err != nil {
		return err
	}
	if len(positional) == 1 {
		*project = positional[0]
	}
	eng := *engine
	if eng == "" {
		eng = os.Getenv("LEANKG_DB_ENGINE")
	}
	st, err := openStoreWith(ctx, *project, eng, "", store.RW)
	if err != nil {
		return verbFatal(fmt.Errorf("vacuum: open store: %w", err))
	}
	defer st.Close()
	if err := st.Migrate(ctx); err != nil {
		return verbFatal(fmt.Errorf("vacuum: migrate: %w", err))
	}

	if *pageSize > 0 {
		if eng == "postgres" {
			return verbFatal(fmt.Errorf("vacuum: --page-size applies to the sqlite engine only"))
		}
		// The rewrite needs the write lock and a second copy of the file, so
		// the store is closed first and the rewrite runs on its own
		// connection. It is opt-in and never automatic: rewriting a live
		// store's file layout is an operator's decision.
		path := st.Path()
		if err := st.Close(); err != nil {
			return verbFatal(fmt.Errorf("vacuum: close store: %w", err))
		}
		res, err := store.UpgradePageSize(ctx, path, *pageSize)
		if err != nil {
			return verbFatal(fmt.Errorf("vacuum: page size: %w", err))
		}
		if *quiet {
			fmt.Printf("%d\n", res.AfterBytes-res.BeforeBytes)
			return nil
		}
		fmt.Printf("vacuum: %s page size %d -> %d (%d -> %d bytes), %d vector(s) preserved\n",
			path, res.Before, res.After, res.BeforeBytes, res.AfterBytes, res.Vectors)
		return nil
	}

	if *full {
		before, err := st.Space(ctx)
		if err != nil {
			return verbFatal(fmt.Errorf("vacuum: %w", err))
		}
		if _, err := st.Maintain(ctx, store.MaintainOp{Kind: store.MaintainReclaimFull}); err != nil {
			return verbFatal(fmt.Errorf("vacuum: %w", err))
		}
		// ANALYZE is what --full has always run on PostgreSQL, where the full
		// rewrite is skipped; SQLite reports it as skipped.
		if _, err := st.Maintain(ctx, store.MaintainOp{Kind: store.MaintainAnalyze}); err != nil {
			return verbFatal(fmt.Errorf("vacuum: %w", err))
		}
		if _, err := st.Maintain(ctx, store.MaintainOp{Kind: store.MaintainCheckpoint}); err != nil {
			fmt.Fprintf(os.Stderr, "vacuum: checkpoint: %v\n", err)
		}
		after, err := st.Space(ctx)
		if err != nil {
			return verbFatal(fmt.Errorf("vacuum: %w", err))
		}
		if *quiet {
			// A rewrite can leave the store bigger; the number is the space
			// returned, so a growth is reported as a negative reclaim rather
			// than a signed delta an operator has to decode.
			fmt.Printf("%d\n", before.SizeBytes-after.SizeBytes)
			return nil
		}
		// The full rewrite can leave the store bigger (the auto_vacuum header
		// upgrade), so the summary names the outcome instead of printing a
		// negative "freed" figure.
		fmt.Printf("vacuum: %s full rewrite %d -> %d bytes (%s) on %s\n",
			st.Engine(), before.SizeBytes, after.SizeBytes,
			maintain.Result{Before: before.SizeBytes, After: after.SizeBytes}.ReclaimSummary(),
			before.Path)
		return nil
	}

	unlock, err := lockForSweep(ctx, "vacuum", *project)
	if err != nil {
		return err
	}
	defer unlock()
	res, err := maintain.Pass(ctx, st, maintain.Options{
		MaxPages:     *maxPages,
		MinFreeBytes: 0,
		Logf: func(format string, a ...any) {
			if !*quiet {
				fmt.Fprintf(os.Stderr, format+"\n", a...)
			}
		},
	})
	if err != nil {
		return verbFatal(fmt.Errorf("vacuum: %w", err))
	}
	if *quiet {
		fmt.Printf("%d\n", res.Reclaimed)
		return nil
	}
	// The pass also SWEEPS first (orphan edges, orphan vectors), so the
	// space it reclaimed may be space it made by deleting rows. Report
	// both: "reclaimed 40MB" alone would hide what was removed.
	//
	// The summary names what happened rather than printing a signed delta:
	// the one-time auto_vacuum header upgrade can make the store BIGGER, and
	// "reclaimed -4096 bytes" reads as a bug in the tool.
	fmt.Printf("vacuum: %s %s (%d -> %d, freelist %d -> %d, wal %d)\n",
		res.Engine, res.ReclaimSummary(), res.Before, res.After, res.FreeBefore, res.FreeAfter, res.WALBytes)
	if !res.Sweep.Empty() {
		fmt.Printf("vacuum: swept %d orphan edge(s), %d orphan vector(s), %d stale collection(s) (%d vectors, %d state rows)\n",
			res.Sweep.OrphanEdges, res.Sweep.OrphanVectors,
			res.Sweep.StaleModels, res.Sweep.StaleVectors, res.Sweep.StaleState)
	}
	return nil
}
