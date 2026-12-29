package main

import (
	"context"
	"errors"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/FreePeak/LeanKG/internal/flock"
	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/indexgate"
	"github.com/FreePeak/LeanKG/internal/projectcfg"
	"github.com/FreePeak/LeanKG/internal/registry"
	"github.com/FreePeak/LeanKG/internal/setup"
	"github.com/FreePeak/LeanKG/internal/store"
)

// maybeAutoIndexOnStart ports the Rust MCP auto-index-on-start gate
// (server.rs auto_index_if_needed): for an already-initialized project,
// consult mcp.auto_index_on_start / require_git_for_auto_index /
// auto_index_threshold_minutes (+ LEANKG_SKIP_FRESHNESS_CHECK) and, on the
// positive branch, run the incremental index in the BACKGROUND so the
// listener binds immediately (Rust spawned it for exactly that reason — a
// freshness reindex over a polyrepo used to block /health for tens of
// minutes).
func maybeAutoIndexOnStart(ctx context.Context, dir string, readOnly bool, run index.Runner, at ...*store.OpenOptions) {
	server := append(at, nil)[0]
	if info, err := os.Stat(filepath.Join(dir, ".leankg")); err != nil || !info.IsDir() {
		return
	}
	if repoParent(ctx, dir) {
		log.Printf("auto-index on start: skipped: %s holds repositories and is indexed as none; they answer", dir)
		return
	}
	cfg := projectcfg.LoadOrDefault(dir).MCP

	decide := func() (indexgate.Decision, bool) {
		// The store may live under the config's project_path anchor, not the
		// serve dir itself (cmdServe applies the same anchor above).
		st, err := openAt(ctx, server, dir, store.RO)
		if err != nil {
			log.Printf("auto-index: cannot read store state: %v", err)
			return 0, false
		}
		defer st.Close()
		elements, eerr := st.ElementCount(ctx)
		seq, at, werr := st.Watermark(ctx)
		incomplete, ierr := store.IndexIncomplete(ctx, st)
		// An index of another version is as good as unfinished: the run reads
		// every file again, though git saw no change.
		outdated, oerr := index.Outdated(ctx, st)
		state := indexgate.StoreState{
			Elements:    elements,
			LastWrite:   at,
			LastWriteOK: werr == nil && eerr == nil && ierr == nil && oerr == nil && seq > 0,
			HeadSync:    store.HeadSync(ctx, st),
			Incomplete:  incomplete || outdated,
		}
		return indexgate.Decide(cfg, setup.Workspace{Root: dir}, state, readOnly,
			indexgate.SkipFreshnessFromEnv(os.Getenv)), true
	}

	release := func() {}
	decision, ok := decide()
	if !ok {
		return
	}
	if decision.Go() {
		// Never wait: the server answers from the store meanwhile, and reads
		// whatever the holder writes (nothing about the graph is cached).
		unlock, err := index.TryLock(dir)
		if errors.Is(err, flock.ErrHeld) {
			log.Printf("auto-index on start: skipped: another index of this store is running")
			return
		}
		if err != nil {
			log.Printf("auto-index failed: %v", err)
			return
		}
		unlock = sync.OnceFunc(unlock)
		defer unlock()
		release = unlock
		// The holder of a moment ago may have done this work.
		if decision, ok = decide(); !ok {
			return
		}
	}
	log.Printf("auto-index on start: %s", decision)
	if !decision.Go() {
		return
	}
	if run != nil {
		// The run takes the index lock itself, so a second lock, taken while
		// that one is held, keeps every other server from starting a run too.
		done, err := index.TryStartLock(dir)
		if errors.Is(err, flock.ErrHeld) {
			log.Printf("auto-index on start: skipped: another server is indexing this project")
			return
		}
		if err != nil {
			log.Printf("auto-index failed: %v", err)
			return
		}
		defer done()
		release()
	}
	if err := runIndex(ctx, log.Writer(), "", dir, "", "", "", indexMode{run: run, at: server}); err != nil {
		log.Printf("auto-index failed: %v", err)
		return
	}
	release()
	summarizeAfterIndex(ctx, log.Writer(), indexStoreDir("", dir), server)
}

// maybeRunServeSetup ports the Rust LEANKG_SETUP=1 trigger (main.rs:462-494):
// once the server is up, run the setup pipeline (clone -> index -> embed) once
// per clone root, gated on the setup.done marker.
func maybeRunServeSetup(ctx context.Context, dir string, runner func(string) index.Runner) {
	v := os.Getenv("LEANKG_SETUP")
	if v == "" || v == "0" || strings.EqualFold(v, "false") {
		return
	}
	if setup.SetupDone() {
		log.Printf("LEANKG_SETUP=1 but setup already done (marker exists), skipping.")
		return
	}
	log.Printf("LEANKG_SETUP=1 — scheduling setup after the server binds...")
	// Rust polled GET /health for up to 120 s. The Go engine binds its
	// listeners in goroutines without an exported readiness channel, so gate
	// on a short settle; the pipeline only runs index/embed flows, which do
	// not depend on the listener being up.
	select {
	case <-ctx.Done():
		return
	case <-time.After(2 * time.Second):
	}
	res, err := setup.RunSetup(ctx, setup.Options{
		Clone: true, Index: true, Embed: embedAsked(), Status: false,
		Stages: cliStages{out: log.Writer(), runner: runner}, Logf: log.Printf,
	})
	if err != nil {
		log.Printf("LEANKG_SETUP: pipeline failed: %v", err)
		return
	}
	for _, repo := range res.IndexedRepos {
		if rerr := registry.Register(repo.Name, repo.Dir); rerr != nil {
			log.Printf("LEANKG_SETUP: register %s: %v", repo.Name, rerr)
		}
	}
	log.Printf("LEANKG_SETUP: pipeline complete.")
}
