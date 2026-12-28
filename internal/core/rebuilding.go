package core

import (
	"context"

	"github.com/FreePeak/LeanKG/internal/errs"
	"github.com/FreePeak/LeanKG/internal/store"
)

// rebuilding refuses a code question while the store waits for the run that
// follows a drop of its code facts (an upgrade, or `index --rebuild`): it holds
// no whole index yet, so an answer would say "0".
func (e *Engine) rebuilding(ctx context.Context) error {
	if yes, err := store.IndexRebuilding(ctx, e.st); err != nil || !yes {
		return err
	}
	return errs.NewError(errs.IndexUnavailable,
		"the index is being rebuilt, so there is nothing to answer from yet",
		"wait for the running index to finish, or run `leankg index`, then ask again")
}

// IndexIncomplete reports whether the last index run of this store did not
// finish.
func (e *Engine) IndexIncomplete(ctx context.Context) (bool, error) {
	return store.IndexIncomplete(ctx, e.st)
}

// Indexed reports whether this store holds an index: code, or a run that did
// not finish.
func (e *Engine) Indexed(ctx context.Context) (bool, error) {
	n, err := e.st.ElementPresence(ctx)
	if err != nil || n > 0 {
		return n > 0, err
	}
	return e.IndexIncomplete(ctx)
}
