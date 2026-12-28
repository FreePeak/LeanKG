package index

// The search for the repositories a folder holds.

import (
	"context"
	"os"
	"path"
	"path/filepath"
	"slices"
	"time"
)

const (
	repoDepth = 5
	repoLimit = 200
	// RepoBudget is how long a search may take.
	RepoBudget = 5 * time.Second

	depthLimit = "Only folders up to 5 levels down were searched."
	countLimit = "Only the first 200 repositories are listed."
	timeLimit  = "The search stopped after 5 seconds, so some repositories may be missing."
)

// Repos are the repositories below a folder: paths relative to it, with slashes,
// and a sentence for each limit the search hit.
type Repos struct {
	Paths  []string
	Limits []string
}

// IsRepoFolder reports whether dir has a .git folder of its own.
func IsRepoFolder(dir string) bool {
	info, err := os.Lstat(filepath.Join(dir, ".git"))
	return err == nil && info.IsDir()
}

// FindRepos lists the repositories below dir, not dir itself. A repository has a
// .git folder and is not entered; a .git file (a linked worktree, a submodule)
// makes none. Hidden and skipped folders and symbolic links are left out.
func FindRepos(ctx context.Context, dir string) Repos {
	ctx, cancel := context.WithTimeout(ctx, RepoBudget)
	defer cancel()
	return findRepos(ctx, dir, repoLimit)
}

func findRepos(ctx context.Context, dir string, limit int) Repos {
	var out Repos
	hit := func(what string) {
		if !slices.Contains(out.Limits, what) {
			out.Limits = append(out.Limits, what)
		}
	}
	// walk says whether the search goes on.
	var walk func(rel string, depth int) bool
	walk = func(rel string, depth int) bool {
		// A folder that cannot be read is left out.
		entries, _ := os.ReadDir(filepath.Join(dir, filepath.FromSlash(rel)))
		for _, e := range entries {
			if ctx.Err() != nil {
				hit(timeLimit)
				return false
			}
			if !e.IsDir() || skippedDir(e.Name()) {
				continue
			}
			sub := path.Join(rel, e.Name())
			repo := IsRepoFolder(filepath.Join(dir, filepath.FromSlash(sub)))
			switch {
			case repo && len(out.Paths) >= limit:
				hit(countLimit)
				return false
			case repo:
				out.Paths = append(out.Paths, sub)
			case depth < repoDepth:
				if !walk(sub, depth+1) {
					return false
				}
			default:
				hit(depthLimit)
			}
		}
		return true
	}
	walk("", 1)
	return out
}
