package dashboard

// The folder that holds several listed repositories can be chosen like one
// project. It is read from the list of projects each time, so a repository the
// reader may not see is in no folder, and nothing is stored.

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/pathguard"
	"github.com/FreePeak/LeanKG/internal/telemetry"
)

type folder struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	PathLabel string   `json:"path_label"`
	Repos     []string `json:"repos"` // project ids
	members   []project
}

// folders are the folders that hold two or more repositories no offered folder
// below them holds; one may lie inside another, and each counts all below it.
// The home folder, what lies above it and the root are never one. A project
// inside another is part of it, not a repository of its own.
func (s *Server) folders(all []project) []folder {
	repos := slices.DeleteFunc(slices.Clone(all), func(p project) bool {
		return slices.ContainsFunc(all, func(o project) bool { return o.dir != p.dir && pathguard.Within(p.dir, o.dir) })
	})
	home := ""
	if s.opts.UserHome != "" {
		home = index.CanonicalRoot(s.opts.UserHome)
	}
	above := map[string]bool{}
	for _, p := range repos {
		for d := filepath.Dir(p.dir); d != filepath.Dir(d) && (home == "" || !pathguard.Within(home, d)); d = filepath.Dir(d) {
			above[d] = true
		}
	}
	// Deepest first: a path inside another is longer than it.
	dirs := slices.SortedFunc(maps.Keys(above), func(a, b string) int { return cmp.Or(len(b)-len(a), strings.Compare(a, b)) })
	grouped, found := map[string]bool{}, []string{}
	for _, d := range dirs {
		var free []string
		for _, p := range repos {
			if !grouped[p.dir] && pathguard.Within(p.dir, d) {
				free = append(free, p.dir)
			}
		}
		if len(free) < 2 {
			continue
		}
		for _, dir := range free {
			grouped[dir] = true
		}
		found = append(found, d)
	}
	slices.Sort(found)
	out := []folder{}
	for _, d := range found {
		sum := sha256.Sum256([]byte(d))
		name := filepath.Base(d)
		// No project id holds a "/".
		f := folder{ID: "folder/" + name + "~" + hex.EncodeToString(sum[:4]), Name: name, PathLabel: s.pathLabel(d)}
		for _, p := range repos {
			if pathguard.Within(p.dir, d) {
				f.Repos, f.members = append(f.Repos, p.ID), append(f.members, p)
			}
		}
		out = append(out, f)
	}
	return out
}

// named are the projects id stands for: one, the repositories of a folder, or
// none. It is the one place a project choice is read.
func (s *Server) named(all []project, id string) []project {
	if i := slices.IndexFunc(all, func(p project) bool { return p.ID == id }); i >= 0 {
		return all[i : i+1]
	}
	for _, f := range s.folders(all) {
		if f.ID == id {
			return f.members
		}
	}
	return nil
}

// folderStore is the ledger narrowed to the repositories of one folder, so that
// every report counts from their rows together and none averages an average. It
// also notes which repository each look-up and session is of.
type folderStore struct {
	telemetry.Store
	repos []project
	paths []string            // the project paths the ledger holds for them
	of    map[string]string   // recorded path -> project id, "" for none
	rows  map[string][]string // look-up or session id -> project ids
}

func newFolderStore(st telemetry.Store, repos []project) *folderStore {
	f := &folderStore{Store: st, repos: repos, of: map[string]string{}, rows: map[string][]string{}}
	for _, p := range repos {
		f.paths = append(f.paths, p.paths...)
	}
	return f
}

// repo is the id of the repository that recorded path lies in, "" outside all.
func (f *folderStore) repo(path string) string {
	id, ok := f.of[path]
	if !ok && path != "" {
		dir := index.CanonicalRoot(telemetry.ExpandHome(path))
		if i := slices.IndexFunc(f.repos, func(p project) bool { return pathguard.Within(dir, p.dir) }); i >= 0 {
			id = f.repos[i].ID
		}
		f.of[path] = id
	}
	return id
}

func (f *folderStore) note(row, repo string) {
	if !slices.Contains(f.rows[row], repo) {
		f.rows[row] = append(f.rows[row], repo)
		slices.Sort(f.rows[row])
	}
}

// page applies the offset and limit of q, which count the folder's rows only.
func page[T any](in []T, q telemetry.CallFilter) []T {
	in = in[min(q.Offset, len(in)):]
	if q.Limit > 0 {
		in = in[:min(q.Limit, len(in))]
	}
	return in
}

// merged asks the ledger once for each recorded path of the folder, so that the
// ledger filters before it limits and no other project's row is held: at most
// offset+limit rows a path. newest is the ledger's own order.
func merged[T any](f *folderStore, q telemetry.CallFilter, read func(telemetry.CallFilter) ([]T, error), newest func(a, b T) int) ([]T, error) {
	each := q
	each.Offset = 0
	if q.Limit > 0 {
		each.Limit = q.Offset + q.Limit
	}
	var out []T
	for _, path := range f.paths {
		if q.Project != "" && q.Project != path {
			continue
		}
		each.Project = path
		rows, err := read(each)
		if err != nil {
			return nil, err
		}
		out = append(out, rows...)
	}
	slices.SortFunc(out, newest)
	return page(out, q), nil
}

func (f *folderStore) Calls(ctx context.Context, q telemetry.CallFilter) ([]telemetry.CallEvent, error) {
	out, err := merged(f, q, func(q telemetry.CallFilter) ([]telemetry.CallEvent, error) { return f.Store.Calls(ctx, q) },
		func(a, b telemetry.CallEvent) int {
			return cmp.Or(b.TS.Compare(a.TS), strings.Compare(b.ID, a.ID))
		})
	for _, c := range out {
		f.note(c.ID, f.repo(c.Project))
		f.note(c.SessionID, f.repo(c.Project))
	}
	return out, err
}

func (f *folderStore) Sessions(ctx context.Context, q telemetry.CallFilter) ([]telemetry.Session, error) {
	return merged(f, q, func(q telemetry.CallFilter) ([]telemetry.Session, error) { return f.Store.Sessions(ctx, q) },
		func(a, b telemetry.Session) int {
			return cmp.Or(b.LastTS.Compare(a.LastTS), strings.Compare(b.ID, a.ID))
		})
}

// MemoryEvents reads them all first: the ledger cannot filter them by folder.
func (f *folderStore) MemoryEvents(ctx context.Context, q telemetry.CallFilter) ([]telemetry.MemoryEvent, error) {
	every := q
	every.Limit, every.Offset = 0, 0
	all, err := f.Store.MemoryEvents(ctx, every)
	return page(slices.DeleteFunc(all, func(m telemetry.MemoryEvent) bool { return f.repo(m.Cwd) == "" }), q), err
}

// labelled adds "repos" to every row of a folder's report that is a look-up or
// a session; a report of anything else is returned as it is.
func (rc reqCtx) labelled(v any) (any, error) {
	f, ok := rc.st.(*folderStore)
	if !ok {
		return v, nil
	}
	body, err := json.Marshal(withEmptyLists(v))
	if err != nil {
		return nil, err
	}
	var tree any
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	if err := dec.Decode(&tree); err != nil {
		return nil, err
	}
	f.label(tree)
	return tree, nil
}

func (f *folderStore) label(v any) {
	switch x := v.(type) {
	case map[string]any:
		for _, child := range x {
			f.label(child)
		}
		if id, _ := x["id"].(string); f.rows[id] != nil {
			x["repos"] = f.rows[id]
		}
	case []any:
		for _, child := range x {
			f.label(child)
		}
	}
}

// covers reports whether the request's project choice takes in p.
func (rc reqCtx) covers(p project) bool {
	if rc.chosen != nil {
		return rc.chosen[p.dir]
	}
	return rc.opts.Project == "" || p.path == rc.opts.Project
}
