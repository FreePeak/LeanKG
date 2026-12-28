package dashboard

// The folder chooser of "Add project". A path comes from the page here, so
// these routes answer only a reader who may start runs, with the CSRF token and
// this server's own Host and Origin. They are POSTs, which carry an Origin.
// They give names of folders and counts of files, never contents or sizes.

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/FreePeak/LeanKG/internal/gitobj"
	"github.com/FreePeak/LeanKG/internal/httpx"
	"github.com/FreePeak/LeanKG/internal/index"
)

const (
	folderLimit = 500    // entries in one answer
	fileLimit   = 100000 // files counted in a folder without git
)

type folderEntry struct {
	Name    string `json:"name"`
	Git     bool   `json:"git"`
	Indexed bool   `json:"indexed"`
}

type folderListing struct {
	Path    string        `json:"path"`
	Parent  string        `json:"parent"` // "" at the top
	Entries []folderEntry `json:"entries"`
	Limit   int           `json:"limit"`
	Cut     bool          `json:"cut"`
}

type folderFacts struct {
	Path    string `json:"path"`
	Git     bool   `json:"git"` // the root of a git repository
	Files   int    `json:"files"`
	More    bool   `json:"more"` // files stopped at the limit
	Indexed bool   `json:"indexed"`
	Refusal string `json:"refusal"`
	// A folder that holds several repositories lists them.
	Repos  []repoFacts `json:"repos,omitempty"`
	Limits []string    `json:"limits,omitempty"`
	PartOf string      `json:"part_of"` // the project that already holds this code
	Holds  string      `json:"holds"`   // a project inside this folder
}

// onDisk is dir as the disk spells it, so that another letter case or mount
// path of a folder does not make a second project of it.
func onDisk(dir string) string {
	if short, ok := strings.CutPrefix(dir, index.DataVolume); ok && index.SameFolder(short, dir) {
		dir = short
	}
	parent, name := filepath.Dir(dir), filepath.Base(dir)
	if parent == dir {
		return dir
	}
	parent = onDisk(parent)
	dir = filepath.Join(parent, name)
	entries, err := os.ReadDir(parent)
	if err != nil || slices.ContainsFunc(entries, func(e fs.DirEntry) bool { return e.Name() == name }) {
		return dir
	}
	for _, e := range entries {
		if spelled := filepath.Join(parent, e.Name()); index.SameFolder(spelled, dir) {
			return spelled
		}
	}
	return dir
}

// resolveFolder is the folder path names, with symbolic links resolved, or the
// refusal and its status.
func (s *Server) resolveFolder(path string) (string, int, string) {
	if !filepath.IsAbs(path) {
		return "", http.StatusBadRequest, "Give the whole path of the folder, from the top."
	}
	dir, err := filepath.EvalSymlinks(filepath.Clean(path))
	if errors.Is(err, fs.ErrNotExist) {
		return "", http.StatusConflict, "This folder is not on this machine."
	}
	if err != nil {
		return "", http.StatusConflict, "This folder cannot be read."
	}
	dir = onDisk(dir)
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return "", http.StatusConflict, "This is not a folder."
	}
	if dir == filepath.Dir(dir) {
		return "", http.StatusConflict, "The top of the file system is not opened from here."
	}
	if index.Within(dir, s.opts.Home) {
		return "", http.StatusConflict, "This is LeanKG's own folder."
	}
	return dir, 0, ""
}

// folder says what dir is and whether it may be indexed; all are the projects.
func (s *Server) folder(ctx context.Context, path string, all []project) (folderFacts, int) {
	dir, status, refusal := s.resolveFolder(path)
	f := folderFacts{Path: dir, Refusal: refusal}
	if refusal != "" {
		return f, status
	}
	// The home folder, and any folder that holds it.
	if index.Within(s.opts.UserHome, dir) {
		f.Refusal = "The home folder is not indexed as one project. Choose a folder inside it."
		return f, http.StatusConflict
	}
	has, done := s.probe()
	f.Indexed = has(ctx, dir)
	done()
	f.PartOf = holder(all, dir)
	if p, ok := sameProject(all, dir); ok {
		f.Path, f.Indexed, dir = p.dir, true, p.dir
	}
	if gitobj.IsRepoRoot(ctx, dir) {
		if blobs, err := gitobj.ListHEAD(ctx, dir); err == nil {
			f.Git, f.Files = true, len(blobs)
			// An umbrella repository also offers the ones below it.
			if found := index.FindRepos(ctx, dir); len(found.Paths) > 0 {
				f.Repos = s.repos(ctx, dir, found.Paths, all)
				f.Limits = repoLimits(found.Limits, f.Repos)
			}
			return f, 0
		}
	}
	if found := index.FindRepos(ctx, dir); len(found.Paths) > 1 {
		if p, ok := sameProject(all, dir); ok {
			f.PartOf = p.Name // indexed as one project
		}
		f.Repos = s.repos(ctx, dir, found.Paths, all)
		f.Limits = repoLimits(found.Limits, f.Repos)
		return f, 0
	}
	f.Holds = held(all, dir)
	repos := 0
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || ctx.Err() != nil {
			return ctx.Err() // an entry that cannot be read is left out
		}
		if d.Name() == ".git" && d.IsDir() {
			repos++
		}
		switch {
		case repos > 1 || f.Files >= fileLimit:
			return fs.SkipAll
		case d.IsDir() && p != dir && index.SkippedDir(d.Name()):
			return fs.SkipDir
		case d.Type().IsRegular() && d.Name() != ".git":
			f.Files++
		}
		return nil
	})
	f.More = f.Files >= fileLimit
	switch {
	case err != nil:
		f.Refusal = "This folder could not be read to its end."
	case repos > 1:
		f.Refusal = "This folder holds several repositories. Choose one of them."
	default:
		return f, 0
	}
	return f, http.StatusConflict
}

// pathPost reads {"path":p} of a trusted POST; "" is the home folder.
func (s *Server) pathPost(w http.ResponseWriter, r *http.Request) (string, bool) {
	if !s.canIndex(r) {
		httpx.WriteMessage(w, http.StatusForbidden, "this dashboard does not start index runs")
		return "", false
	}
	if !s.trustedPost(w, r) {
		return "", false
	}
	var req struct {
		Path string `json:"path"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxConsentBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		httpx.WriteMessage(w, http.StatusBadRequest, `send {"path":"<folder>"}`)
		return "", false
	}
	if req.Path == "" {
		return s.opts.UserHome, true
	}
	return req.Path, true
}

func (s *Server) folderCheck(w http.ResponseWriter, r *http.Request) {
	path, ok := s.pathPost(w, r)
	if !ok {
		return
	}
	all, ok := s.listed(w, r)
	if !ok {
		return
	}
	f, status := s.folder(r.Context(), path, all)
	if status == http.StatusBadRequest {
		httpx.WriteMessage(w, status, f.Refusal)
		return
	}
	respondJSON(w, http.StatusOK, f) // a refusal is part of what the page shows
}

func (s *Server) folderList(w http.ResponseWriter, r *http.Request) {
	path, ok := s.pathPost(w, r)
	if !ok {
		return
	}
	dir, status, refusal := s.resolveFolder(path)
	if refusal != "" {
		httpx.WriteMessage(w, status, refusal)
		return
	}
	all, ok := s.listed(w, r)
	if !ok {
		return
	}
	indexed := map[string]bool{}
	for _, p := range all {
		indexed[p.dir] = true
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		httpx.WriteMessage(w, http.StatusConflict, "This folder cannot be read.")
		return
	}
	out := folderListing{Path: dir, Limit: folderLimit, Entries: []folderEntry{}}
	if up := filepath.Dir(dir); up != filepath.Dir(up) {
		out.Parent = up
	}
	for _, e := range entries {
		sub := filepath.Join(dir, e.Name())
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}
		if e.Type()&fs.ModeSymlink != 0 {
			if info, err := os.Stat(sub); err != nil || !info.IsDir() {
				continue
			}
		} else if !e.IsDir() {
			continue
		}
		_, err := os.Lstat(filepath.Join(sub, ".git"))
		out.Entries = append(out.Entries, folderEntry{Name: e.Name(), Git: err == nil, Indexed: indexed[sub]})
	}
	// Repositories first, then by name, which ReadDir already gave.
	slices.SortStableFunc(out.Entries, func(a, b folderEntry) int {
		switch {
		case a.Git == b.Git:
			return 0
		case a.Git:
			return -1
		}
		return 1
	})
	if len(out.Entries) > folderLimit {
		out.Entries, out.Cut = out.Entries[:folderLimit], true
	}
	respondJSON(w, http.StatusOK, out)
}
