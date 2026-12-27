package gitobj

import (
	"context"
	"strings"
)

// Change is one path of the working tree (or index) that differs from HEAD.
type Change struct {
	Path      string // slash-separated, relative to the repository root
	Untracked bool   // not in the index and not ignored
}

// WorktreeChanges lists the paths under the repository at root that differ
// from HEAD, plus the untracked files .gitignore does not exclude. A rename is
// its two paths. The caller bounds the run through ctx. It never takes
// index.lock, and it runs no fsmonitor hook.
func WorktreeChanges(ctx context.Context, root string) ([]Change, error) {
	out, stderr, err := runGit(ctx, root, "-c", "core.fsmonitor=false", "status", "--porcelain=v1", "-z",
		"--untracked-files=all", "--no-renames", "--ignore-submodules=all")
	if err != nil {
		return nil, gitErr("git status failed", stderr, err)
	}
	var changes []Change
	for rec := range strings.SplitSeq(string(out), "\x00") {
		// "XY path": two status letters and a space.
		if len(rec) > 3 {
			changes = append(changes, Change{Path: rec[3:], Untracked: strings.HasPrefix(rec, "??")})
		}
	}
	return changes, nil
}
