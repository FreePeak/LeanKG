package core

import (
	"context"
	"sync"

	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/store"
)

// ListStore is the store roles ListStatus reads.
type ListStore interface {
	store.ElementReader
	store.KV
	store.Inventories
	Files(context.Context) ([]store.FileRecord, error)
}

// ListStatus is the part of Status that a list of projects shows, read without
// an engine: "elements" is 0 when the store holds no index. root is the git
// tree to look at before "fresh" can be said, "" when there is none.
func ListStatus(ctx context.Context, st ListStore) (status map[string]any, root string, err error) {
	held, err := store.HoldsIndex(ctx, st)
	if err != nil || !held {
		return map[string]any{"elements": 0}, "", err
	}
	incomplete, err := store.IndexIncomplete(ctx, st)
	if err != nil {
		return nil, "", err
	}
	_, at, err := st.Watermark(ctx)
	if err != nil {
		return nil, "", err
	}
	old, err := index.Outdated(ctx, st)
	if err != nil {
		return nil, "", err
	}
	fresh := store.Freshness(ctx, st, 1)
	if old {
		fresh = store.FreshnessPossiblyStale
	}
	if fresh == store.FreshnessFresh {
		_, root, _ = store.GitSource(ctx, st)
	}
	status = map[string]any{"elements": 1, "incomplete": incomplete, "freshness": fresh, "watermark": map[string]any{"at": at}}
	if old {
		status[outdatedField] = OutdatedReason
	}
	return status, root, nil
}

// Trees remembers the working-tree checks of projects that have no engine.
type Trees struct{ byRoot sync.Map }

// Demote takes "fresh" back from status when the tree at root has changes or
// cannot be checked.
func (t *Trees) Demote(ctx context.Context, status map[string]any, root string) {
	fresh := newWorktreeCache()
	c, _ := t.byRoot.LoadOrStore(root, &fresh)
	if s := c.(*worktreeCache).at(ctx, root); len(s.files) > 0 || s.unchecked != "" {
		demoteFreshness(status)
	}
}
