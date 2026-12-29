// The index runs and field children of one server. serve ends them and waits for
// them before it closes its stores: a run that outlives the server still writes
// the project and the LeanKG home.
package main

import (
	"context"
	"sync"

	"github.com/FreePeak/LeanKG/internal/core"
	"github.com/FreePeak/LeanKG/internal/index"
)

type indexRuns struct {
	ending context.Context // done once the runs are asked to end
	end    context.CancelFunc
	mu     sync.Mutex
	closed bool
	wg     sync.WaitGroup
}

func newIndexRuns() *indexRuns {
	r := &indexRuns{}
	r.ending, r.end = context.WithCancel(context.Background())
	return r
}

// join counts in one run under ctx, which end cancels too. done counts it out.
// Not ok means the server has stopped.
func (r *indexRuns) join(ctx context.Context) (_ context.Context, done func(), ok bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return ctx, nil, false
	}
	r.wg.Add(1)
	ctx, cancel := context.WithCancel(ctx)
	unhook := context.AfterFunc(r.ending, cancel)
	return ctx, func() { unhook(); cancel(); r.wg.Done() }, true
}

// runner is run as a run of this server.
func (r *indexRuns) runner(run index.Runner) index.Runner {
	return func(ctx context.Context, dir string) (index.Result, error) {
		ctx, done, ok := r.join(ctx)
		if !ok {
			return index.Result{}, context.Canceled
		}
		defer done()
		return run(ctx, dir)
	}
}

// fields is run as a run of this server: a stop ends its child too.
func (r *indexRuns) fields(run core.FieldRunner) core.FieldRunner {
	return func(ctx context.Context, req core.FieldRequest) (core.FieldReply, error) {
		ctx, done, ok := r.join(ctx)
		if !ok {
			return core.FieldReply{}, context.Canceled
		}
		defer done()
		return run(ctx, req)
	}
}

// start runs fn in the background as a run of this server.
func (r *indexRuns) start(ctx context.Context, fn func(context.Context)) {
	ctx, done, ok := r.join(ctx)
	if !ok {
		return
	}
	go func() {
		defer done()
		fn(ctx)
	}()
}

// stop ends every run and waits for them: a child has stopGrace to end. It
// returns at once when nothing runs.
func (r *indexRuns) stop() {
	r.mu.Lock()
	r.closed = true
	r.mu.Unlock()
	r.end()
	r.wg.Wait()
}
