package dashboard

// A folder of repositories: each one is its own project, and a repository that
// is indexed already keeps the folder it was recorded with.

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/FreePeak/LeanKG/internal/gitobj"
	"github.com/FreePeak/LeanKG/internal/index"
)

type repoFacts struct {
	Path      string     `json:"path"`  // below the chosen folder, with slashes
	Files     int        `json:"files"` // tracked; -1 when they were not counted
	NoCommits bool       `json:"no_commits"`
	Indexed   *bool      `json:"indexed"` // nil when the time ran out first
	IndexedAt *time.Time `json:"indexed_at"`
	PartOf    string     `json:"part_of"` // the project that already holds its code
}

// sameProject is the listed project of dir, however either path is spelled.
func sameProject(all []project, dir string) (project, bool) {
	want, err := os.Stat(dir)
	if err != nil {
		return project{}, false
	}
	i := slices.IndexFunc(all, func(p project) bool {
		info, err := os.Stat(p.dir)
		return err == nil && os.SameFile(info, want)
	})
	if i < 0 {
		return project{}, false
	}
	return all[i], true
}

// holder names the project that holds dir and is not dir itself. A repository
// does not hold the code of a repository inside it.
func holder(all []project, dir string) string {
	repo := index.IsRepoFolder(dir)
	for _, p := range all {
		if !(repo && index.IsRepoFolder(p.dir)) && index.Within(dir, p.dir) && !index.Within(p.dir, dir) {
			return p.Name
		}
	}
	return ""
}

// held names a project that lies inside dir.
func held(all []project, dir string) string {
	for _, p := range all {
		if index.Within(p.dir, dir) && !index.Within(dir, p.dir) {
			return p.Name
		}
	}
	return ""
}

// repos says of each repository found below dir what is known of it.
func (s *Server) repos(ctx context.Context, dir string, found []string, all []project) []repoFacts {
	ctx, cancel := context.WithTimeout(ctx, index.RepoBudget)
	defer cancel()
	has, done := s.probe()
	defer done()
	states := s.states(ctx, all)
	out := []repoFacts{}
	for _, rel := range found {
		sub := filepath.Join(dir, filepath.FromSlash(rel))
		if index.Within(sub, s.opts.Home) {
			continue // LeanKG's own folder
		}
		r := repoFacts{Path: rel, Files: -1, PartOf: holder(all, sub)}
		blobs, err := gitobj.ListHEAD(ctx, sub)
		switch {
		case err == nil:
			r.Files = len(blobs)
		case errors.Is(err, gitobj.ErrNoHEAD):
			r.Files, r.NoCommits = 0, true
		}
		if p, ok := sameProject(all, sub); ok {
			yes := true
			r.Indexed, r.IndexedAt = &yes, states(p.dir).IndexedAt
		} else if indexed := has(ctx, sub); indexed || ctx.Err() == nil {
			r.Indexed = &indexed
		}
		out = append(out, r)
	}
	return out
}

// repoLimits are the limits of the search, and of reading what was found.
func repoLimits(search []string, repos []repoFacts) []string {
	if slices.ContainsFunc(repos, func(r repoFacts) bool { return r.Indexed == nil }) {
		return append(search, "Time ran out, so it is not known whether some of these are indexed.")
	}
	return search
}

// folderJob is the run of dir: that of its project when it has one.
func folderJob(all []project, dir, name string, indexed bool) *indexJob {
	if p, ok := sameProject(all, dir); ok {
		return &indexJob{Project: p.ID, Name: p.Name, Root: p.dir, State: jobWaiting}
	}
	return &indexJob{Name: name, Root: dir, First: !indexed, State: jobWaiting}
}

// repoJobs are the runs of the repositories of f chosen by their listed paths.
// One that is not in the fresh list, or no longer passes, refuses them all.
func (s *Server) repoJobs(f folderFacts, chosen []string, all []project) ([]*indexJob, string) {
	var jobs []*indexJob
	for i, rel := range chosen {
		if slices.Contains(chosen[:i], rel) {
			continue
		}
		n := slices.IndexFunc(f.Repos, func(r repoFacts) bool { return r.Path == rel })
		if n < 0 {
			return nil, "One of these is not a repository of this folder. Open the folder again."
		}
		dir, status, refusal := s.resolveFolder(filepath.Join(f.Path, filepath.FromSlash(rel)))
		if status == 0 && !index.Within(dir, f.Path) {
			refusal = "One of these lies outside the chosen folder."
		}
		if refusal != "" {
			return nil, refusal
		}
		// An unknown state is not said to be the first run.
		j := folderJob(all, dir, rel, f.Repos[n].Indexed == nil || *f.Repos[n].Indexed)
		j.Name, j.Batch = rel, f.Path
		jobs = append(jobs, j)
	}
	return jobs, ""
}

// chosenJobs are the runs a chosen folder asks for, or the refusal.
func (s *Server) chosenJobs(ctx context.Context, path string, chosen []string, confirm bool, all []project) ([]*indexJob, int, string) {
	f, status := s.folder(ctx, path, all)
	if f.Refusal != "" {
		return nil, status, f.Refusal
	}
	if len(chosen) > 0 {
		jobs, refusal := s.repoJobs(f, chosen, all)
		return jobs, http.StatusConflict, refusal
	}
	switch {
	case !f.Git && len(f.Repos) > 0:
		return nil, http.StatusConflict, "This folder holds several repositories. Choose them in its list."
	case !f.Git && !confirm:
		return nil, http.StatusConflict, "This folder is not a git repository. Confirm to index it."
	}
	return []*indexJob{folderJob(all, f.Path, filepath.Base(f.Path), f.Indexed)}, 0, ""
}
