package projects

import (
	"context"
	"sync"

	"github.com/FreePeak/LeanKG/internal/core"
	"github.com/FreePeak/LeanKG/internal/setupcfg"
	"github.com/FreePeak/LeanKG/internal/store"
)

// treeChecks is how many working trees a list looks at in one go.
const treeChecks = 16

// States is what a list of projects says of each of dirs, read from their
// stores: no project is opened. A folder that cannot be read has no entry.
func (r *Router) States(ctx context.Context, dirs []string) map[string]map[string]any {
	probe := store.NewProbe(r.cfg.engineName())
	defer probe.Close()
	out := map[string]map[string]any{}
	var wg sync.WaitGroup
	slots := make(chan struct{}, treeChecks)
	for _, given := range dirs {
		status, root, err := r.listStatus(ctx, probe, canonical(given))
		if err != nil {
			r.cfg.Logf("projects: state of %s: %v", given, err)
			continue
		}
		out[given] = status
		if root == "" {
			continue
		}
		wg.Add(1)
		slots <- struct{}{}
		go func() {
			defer func() { <-slots; wg.Done() }()
			r.trees.Demote(ctx, status, root)
		}()
	}
	wg.Wait()
	return out
}

func (r *Router) listStatus(ctx context.Context, probe *store.Probe, dir string) (map[string]any, string, error) {
	if dir == r.def {
		r.mu.Lock()
		p := r.entries[dir]
		r.mu.Unlock()
		if p != nil { // the seeded default: opened its own way
			if st, ok := p.Store.(core.ListStore); ok {
				return core.ListStatus(ctx, st)
			}
		}
	} else {
		setupcfg.MarkShared(dir)
	}
	st, done, err := probe.Store(ctx, storeDir(dir), r.cfg.PGURL)
	if err != nil || st == nil {
		return map[string]any{"elements": 0}, "", err
	}
	defer done()
	return core.ListStatus(ctx, st)
}
