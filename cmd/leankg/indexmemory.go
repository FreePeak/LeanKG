package main

import (
	"fmt"
	"os"
	"runtime/debug"
	"runtime/metrics"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/FreePeak/LeanKG/internal/store"
)

// indexMaxMB is the memory an index run may use. golang/go needs about 500 MB.
const indexMaxMB = 2048

// indexMemoryLimit is the limit in bytes; LEANKG_INDEX_MAX_MB changes it, 0
// turns it off.
func indexMemoryLimit() uint64 {
	if n, err := strconv.ParseUint(os.Getenv("LEANKG_INDEX_MAX_MB"), 10, 32); err == nil {
		return n << 20
	}
	return indexMaxMB << 20
}

// memoryTick is how often the guard looks; a child whose memory doubles in one
// step looks more often.
var memoryTick = 200 * time.Millisecond

// guardIndexMemory ends the process when it uses more than limit, so that a
// repository that LeanKG handles badly costs one failed run and not the
// machine. It ends at once: code that runs away does not ask a context, and a
// killed run leaves a store that says it is incomplete. The collector works
// harder from 80 percent on. The returned function ends the watch.
func guardIndexMemory(limit uint64, exceeded func(string)) func() {
	if limit == 0 {
		return func() {}
	}
	restore := func() {}
	if os.Getenv("GOMEMLIMIT") == "" {
		old := debug.SetMemoryLimit(int64(limit / 10 * 8))
		restore = func() { debug.SetMemoryLimit(old) }
	}
	done := make(chan struct{})
	go func() {
		use := []metrics.Sample{{Name: "/memory/classes/total:bytes"}, {Name: "/memory/classes/heap/released:bytes"}}
		tick := time.NewTicker(memoryTick)
		defer tick.Stop()
		for {
			select {
			case <-done:
				return
			case <-tick.C:
			}
			metrics.Read(use)
			if use[0].Value.Uint64()-use[1].Value.Uint64() > limit {
				exceeded(fmt.Sprintf("index: stopped because it needed more than %d MB of memory; the index is incomplete. Please report the repository; LEANKG_INDEX_MAX_MB allows more", limit>>20))
				return
			}
		}
	}()
	return sync.OnceFunc(func() { close(done); restore() })
}

// guardIndexRun puts the memory ceiling on a command that indexes and ends with
// it. A serving process must not use it: it would end the server.
var guardIndexRun = func() (stop func()) { return guardIndexMemory(indexMemoryLimit(), endIndex) }

// noteStopped records on the store being indexed why the process ends.
var noteStopped atomic.Pointer[func(string)]

// noteStopsAt makes the store o names the one that records why this process was
// ended. It comes before the store is opened: the ceiling can end a run at any
// moment. A project directory that does not exist is left alone.
func noteStopsAt(o store.OpenOptions) {
	if info, err := os.Stat(o.ProjectDir); err != nil || !info.IsDir() {
		return
	}
	note := store.StopNoterAt(o)
	noteStopped.Store(&note)
}

func endIndex(reason string) {
	store.KeepStopNotes() // never released: the run must not clear the reason
	fmt.Fprintln(os.Stderr, reason)
	if note := noteStopped.Load(); note != nil {
		(*note)(reason)
	}
	os.Exit(1)
}
