package core

import (
	"context"

	"github.com/FreePeak/LeanKG/internal/errs"
	"github.com/FreePeak/LeanKG/internal/store"
)

// rebuilding refuses a code question while the store waits for the first index
// after an upgrade: it holds no code yet, so an answer would say "0".
func (e *Engine) rebuilding(ctx context.Context) error {
	if yes, err := store.IndexRebuilding(ctx, e.st); err != nil || !yes {
		return err
	}
	return errs.NewError(errs.IndexUnavailable,
		"the index is being rebuilt after an upgrade of leankg, so there is nothing to answer from yet",
		"wait for the running index to finish, or run `leankg index`, then ask again")
}
