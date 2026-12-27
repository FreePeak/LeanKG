package core

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/FreePeak/LeanKG/internal/gitobj"
	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/store"
)

// The graph of a git-backed project holds HEAD, so an uncommitted change is not
// in it. freshness and head_sync cannot say so; the worktree field does.
const (
	worktreeTTL     = 3 * time.Second // how long one git status answers for
	worktreeTimeout = time.Second     // the bound on one git status
	worktreeBackoff = time.Minute     // the wait after a check that failed or timed out
	worktreeSample  = 5
	worktreeNote    = "The graph holds HEAD, not these uncommitted changes: read changed files directly or use grep."
)

// worktreeCache is the last worktree check of the engine's project. The lock is
// held over the check, so concurrent callers share one git run.
type worktreeCache struct {
	mu      sync.Mutex
	check   func(ctx context.Context, root string) ([]string, error)
	ttl     time.Duration
	backoff time.Duration
	next    time.Time // no new check before this
	root    string
	files   []string
}

// changedFiles returns the sorted repo-relative paths of the indexable files
// that differ from HEAD. It is empty for a clean tree, for a store that was not
// built from git, and when git fails or is too slow.
func (e *Engine) changedFiles(ctx context.Context) []string {
	_, root, ok := store.GitSource(ctx, e.st)
	if !ok {
		return nil
	}
	c := &e.worktree
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.root != root || !time.Now().Before(c.next) {
		// Detached from the caller's cancel: the result serves later callers.
		tctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), worktreeTimeout)
		defer cancel()
		files, err := c.check(tctx, root)
		wait := c.ttl
		if err != nil {
			files, wait = nil, c.backoff
		}
		c.root, c.files, c.next = root, files, time.Now().Add(wait)
	}
	return c.files
}

func indexableChanges(ctx context.Context, root string) ([]string, error) {
	// Without its own .git, git would answer for an enclosing repository.
	if _, err := os.Stat(filepath.Join(root, ".git")); err != nil {
		return nil, nil
	}
	changes, err := gitobj.WorktreeChanges(ctx, root)
	if err != nil {
		return nil, err
	}
	var files []string
	for _, ch := range changes {
		var size int64
		if info, err := os.Lstat(filepath.Join(root, filepath.FromSlash(ch.Path))); err == nil {
			// An untracked symlink is not a file the index would take.
			if ch.Untracked && !info.Mode().IsRegular() {
				continue
			}
			size = info.Size()
		}
		// A tracked file past the size cap may still be indexed at HEAD.
		if !ch.Untracked {
			size = 0
		}
		if index.Indexable(ch.Path, size) {
			files = append(files, ch.Path)
		}
	}
	slices.Sort(files)
	return files, nil
}

// stampWorktree adds the worktree field to resp when the tree has changes, and
// marks every hit that lies in a changed file: its line numbers may be wrong.
func (e *Engine) stampWorktree(ctx context.Context, resp map[string]any) {
	files := e.changedFiles(ctx)
	if len(files) == 0 {
		return
	}
	resp["worktree"] = map[string]any{
		"dirty":    true,
		"files":    len(files),
		"sample":   slices.Clone(files[:min(len(files), worktreeSample)]),
		"guidance": worktreeNote,
	}
	for _, h := range hitsOf(resp) {
		path, _ := h["file_path"].(string)
		if _, changed := slices.BinarySearch(files, path); changed {
			h["file_changed"] = true
		}
	}
}
