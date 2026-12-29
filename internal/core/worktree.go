package core

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/FreePeak/LeanKG/internal/gitobj"
	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/store"
)

// The graph of a git-backed project holds HEAD, so an uncommitted change is not
// in it: the worktree field says so, and an answer that relies on a changed file
// is not fresh. A tree git could not check is not known to be clean, so it is
// not fresh either.
const (
	worktreeTTL     = 3 * time.Second // how long one git status answers for
	worktreeTimeout = time.Second     // the bound on one git status
	worktreeBackoff = time.Minute     // the wait after a check that failed or timed out
	worktreeSample  = 5
	worktreeSlow    = "git status took over 1 s" // says worktreeTimeout
	worktreeFailed  = "git status failed"
	uncheckedField  = "index_unchecked" // why an answer's tree was not checked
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
	last    treeState
}

// treeState is what one look at the working tree says: the changed files, or
// why git could not say. Both are empty for a clean tree and for a store that
// was not built from git, which has no tree to check.
type treeState struct {
	files     []string
	unchecked string // worktreeSlow or worktreeFailed
}

// changedFiles returns the sorted repo-relative paths of the indexable files
// that differ from HEAD. It is empty for a clean tree and when the tree was not
// checked: an answer that says how fresh it is reads worktreeState.
func (e *Engine) changedFiles(ctx context.Context) []string {
	return e.worktreeState(ctx).files
}

// worktreeState looks at the working tree. One git run answers every reader of
// the process for worktreeTTL.
func (e *Engine) worktreeState(ctx context.Context) treeState {
	_, root, ok := store.GitSource(ctx, e.st)
	if !ok {
		return treeState{}
	}
	return e.worktree.at(ctx, root)
}

func newWorktreeCache() worktreeCache {
	return worktreeCache{check: indexableChanges, ttl: worktreeTTL, backoff: worktreeBackoff}
}

// at is the state of the tree at root, checked again once it has expired.
func (c *worktreeCache) at(ctx context.Context, root string) treeState {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.root != root || !time.Now().Before(c.next) {
		// Detached from the caller's cancel: the result serves later callers.
		tctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), worktreeTimeout)
		defer cancel()
		files, err := c.check(tctx, root)
		last, wait := treeState{files: files}, c.ttl
		if err != nil {
			last, wait = treeState{unchecked: worktreeFailed}, c.backoff
			// A killed git does not always report the deadline.
			if errors.Is(err, context.DeadlineExceeded) || tctx.Err() != nil {
				last.unchecked = worktreeSlow
			}
		}
		c.root, c.last, c.next = root, last, time.Now().Add(wait)
	}
	return c.last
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
// marks every hit that lies in one of the changed files: its line numbers may
// be wrong. It reports whether there are changes.
func stampWorktree(resp map[string]any, files []string) bool {
	if len(files) == 0 {
		return false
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
	return true
}

// stampUnchecked says on an answer that would read fresh that its tree was not
// checked, and why. An answer that is not fresh says worse news already.
func stampUnchecked(resp map[string]any, why string) {
	if why == "" || resp["freshness"] != store.FreshnessFresh {
		return
	}
	resp[uncheckedField] = why
	demoteFreshness(resp)
}

// demoteFreshness turns a fresh answer into a possibly_stale one.
func demoteFreshness(resp map[string]any) {
	if resp["freshness"] == store.FreshnessFresh {
		resp["freshness"] = store.FreshnessPossiblyStale
	}
}

// namesAny reports whether resp names one of files (sorted): as a path, or as
// the head of a qualified name ("path::symbol") or of a site ("path:line ...").
// It reads the answer as the client gets it, so every shape counts. The echo of
// the request and the worktree field are not part of what the answer relies on.
func namesAny(resp map[string]any, files []string) bool {
	body := maps.Clone(resp)
	delete(body, "query")
	delete(body, "worktree")
	raw, err := json.Marshal(body)
	var v any
	if err != nil || json.Unmarshal(raw, &v) != nil {
		return true // unreadable: freshness cannot be proven
	}
	var walk func(any) bool
	walk = func(v any) bool {
		switch t := v.(type) {
		case string:
			path, _, _ := strings.Cut(t, ":")
			_, found := slices.BinarySearch(files, path)
			return found
		case []any:
			return slices.ContainsFunc(t, walk)
		case map[string]any:
			for k, c := range t {
				if walk(k) || walk(c) {
					return true
				}
			}
		}
		return false
	}
	return walk(v)
}
