package core

import (
	"context"

	"github.com/FreePeak/LeanKG/internal/index"
)

const (
	// indexOutdated is the state line's word for an index of another LeanKG.
	indexOutdated = "built by another LeanKG version"
	// OutdatedReason is what an answer, status and the list of projects say of
	// such an index, under outdatedField.
	OutdatedReason = "index " + indexOutdated + ", run: leankg index ."
	outdatedField  = "index_outdated"
	// headOutdated is the head state of such an index: no commit of it counts.
	headOutdated = "outdated"
)

// outdated is index.Outdated of the engine's store. A store found current is
// read again only after it was written; one found outdated every time, so the
// run that repairs it is seen. A store that cannot be read is not proven
// current.
func (e *Engine) outdated(ctx context.Context) bool {
	seq, _, seqErr := e.st.Watermark(ctx)
	if seqErr == nil && e.currentAt.Load() == seq+1 {
		return false
	}
	old, err := index.Outdated(ctx, e.st)
	if err != nil {
		return true
	}
	if !old && seqErr == nil {
		e.currentAt.Store(seq + 1)
	}
	return old
}
