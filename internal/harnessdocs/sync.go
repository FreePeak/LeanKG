package harnessdocs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/FreePeak/LeanKG/internal/ccmemory"
	"github.com/FreePeak/LeanKG/internal/flock"
	"github.com/FreePeak/LeanKG/internal/leankghome"
	"github.com/FreePeak/LeanKG/internal/memory"
	"github.com/FreePeak/LeanKG/internal/pathguard"
)

// renderVersion is part of every row hash. Bump it when the row mapping or the
// parse changes, so the next run reads and rewrites every file.
const renderVersion = "harness-row-v1"

// rowSource is the Entry.Source of every row.
const rowSource = "harness-docs"

const (
	lockFile    = "harness-sync.lock"
	manifestDir = "harness" // under the memory root, one file per bank
)

// A session start refreshes only this much: more is left to `leankg harness
// sync`, so the hook stays inside its time budget. A removal or a change
// rewrites a bank; an addition only appends to one.
const (
	refreshMaxRemovals = 8
	refreshMaxUpserts  = 64
)

// ErrTooManyChanges means a refresh found more than it applies.
var ErrTooManyChanges = errors.New("harnessdocs: too many changed files to refresh; run `leankg harness sync`")

// PluginsNote says why plugin files are not indexed.
const PluginsNote = "plugin skills, agents and commands are not indexed: which plugins are enabled is recorded only in the settings file, which is never opened"

// Root is the memory root that holds the harness banks: $LEANKG_HOME/memory,
// else the central memory root under home.
func Root(home string) string {
	if os.Getenv("LEANKG_HOME") != "" {
		return filepath.Join(leankghome.Dir(), "memory")
	}
	return memory.GlobalRoot(home)
}

// ErrNotSynced means there is no index to read yet.
var ErrNotSynced = errors.New("harnessdocs: nothing indexed yet; run `leankg harness sync` first")

// Open opens the index for reading. It never creates it.
func Open(ctx context.Context, home string) (*memory.Memory, error) {
	root := Root(home)
	if _, err := os.Stat(filepath.Join(root, "index.db")); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, ErrNotSynced
		}
		return nil, fmt.Errorf("harnessdocs: open index: %s", reasonOf(err))
	}
	return memory.OpenRoot(ctx, root)
}

// SyncOptions selects what one run reads. ProjectDir is any directory of the
// project; empty means user level only.
type SyncOptions struct {
	Home       string
	ProjectDir string
	DryRun     bool
	Wait       bool // block for the lock instead of returning ccmemory.ErrLockHeld
	// Refresh only brings an existing, current index up to date: without one
	// it does nothing, and past the change limits it writes nothing and returns
	// ErrTooManyChanges. The session hook uses it.
	Refresh bool
}

// SyncResult is the outcome of one run.
type SyncResult struct {
	Root            string         `json:"root"`
	Project         string         `json:"project,omitempty"`
	ProjectExcluded bool           `json:"project_excluded,omitempty"`
	Paths           int            `json:"paths"`
	Documents       int            `json:"documents"`
	Read            int            `json:"read"`
	Upserted        int            `json:"upserted"`
	Deleted         int            `json:"deleted"`
	DeletesWithheld bool           `json:"deletes_withheld"`
	ByHarness       map[string]int `json:"by_harness"`
	ByKind          map[string]int `json:"by_kind"`
	Skipped         []Skipped      `json:"skipped"`
	Note            string         `json:"note"`
	replaced        int            // rows rewritten in place
}

// manifest is what a bank holds, kept beside it so a run that changes nothing
// reads no bank and opens no database.
type manifest struct {
	Render string            `json:"render"`
	Rows   map[string]string `json:"rows"`  // document id to row hash
	Files  map[string]cached `json:"files"` // by redacted real path
}

// bankPlan is one scope's writes.
type bankPlan struct {
	scope    scopeBanks
	old      manifest
	next     manifest
	upserts  []*document
	hashes   map[string]string
	replace  []string
	deletes  []string
	withheld bool
}

// Sync makes the harness banks equal the harness files. User-level files go to
// one bank and each project's files to its own. Deletes are withheld for a
// scope whose scan failed or found nothing. An excluded project is purged.
func Sync(ctx context.Context, opts SyncOptions) (SyncResult, error) {
	root := Root(opts.Home)
	res := SyncResult{Root: memory.Redact(root), ByHarness: map[string]int{}, ByKind: map[string]int{}, Skipped: []Skipped{}, Note: PluginsNote}
	if err := ctx.Err(); err != nil {
		return res, err
	}
	// The deny-list and the exclude registry are the central ones, wherever
	// LEANKG_HOME puts the harness banks.
	if err := ccmemory.InstallDenyList(memory.GlobalRoot(opts.Home)); err != nil {
		return res, err
	}
	x, err := ccmemory.LoadExclusions(memory.GlobalRoot(opts.Home))
	if err != nil {
		return res, err
	}
	render := renderVersion + "\x00" + memory.ScrubDigest()
	if opts.Refresh {
		var m manifest
		data, err := os.ReadFile(manifestPath(root, globalScope().name))
		if err != nil || json.Unmarshal(data, &m) != nil || m.Render != hashOf(render) {
			return res, nil // nothing to refresh: the first index is `harness sync`
		}
	}
	project := projectRoot(opts.Home, opts.ProjectDir)
	if project != "" {
		res.Project = memory.Redact(project)
		res.ProjectExcluded = x.Excluded(project)
	}
	dirs := baseDirs(opts.Home, project)

	release := func() {}
	defer func() { release() }()
	locked := false
	var plans []bankPlan
	for _, scope := range []string{ScopeUser, ScopeProject} {
		if scope == ScopeProject && project == "" {
			continue
		}
		banks := globalScope()
		if scope == ScopeProject {
			banks = projectScope(resolved(project))
		}
		// The lock is taken before the first read of an existing index; an empty
		// one is created only when there is something to write.
		if !locked && !opts.DryRun && exists(filepath.Join(root, "index.db")) {
			if release, err = takeLock(root, opts.Wait); err != nil {
				release = func() {}
				return res, err
			}
			locked = true
		}
		old, err := readManifest(ctx, root, banks)
		if err != nil {
			return res, err
		}
		var found scanResult
		excluded := scope == ScopeProject && res.ProjectExcluded
		if !excluded {
			var cache map[string]cached
			if old.Render == hashOf(render) {
				cache = old.Files
			}
			if found, err = scan(ctx, scope, dirs, x, cache); err != nil {
				return res, err
			}
		}
		p := plan(banks, render, old, found, excluded)
		res.add(found, p)
		plans = append(plans, p)
	}
	if opts.DryRun {
		return res, nil
	}
	plans = slices.DeleteFunc(plans, func(p bankPlan) bool {
		nothing := len(p.upserts) == 0 && len(p.deletes) == 0
		return nothing && (p.old.equal(p.next) || len(p.old.Rows)+len(p.next.Rows) == 0)
	})
	if len(plans) == 0 {
		return res, ctx.Err()
	}
	if opts.Refresh && (res.Upserted > refreshMaxUpserts || res.Deleted+res.replaced > refreshMaxRemovals) {
		return res, ErrTooManyChanges
	}
	if !locked {
		if release, err = takeLock(root, opts.Wait); err != nil {
			release = func() {}
			return res, err
		}
	}
	return res, apply(ctx, root, plans)
}

// scopeBanks are the banks of one scope and the name of its manifest. The
// user scope is split over several banks, a project is one.
type scopeBanks struct {
	name  string
	all   []string
	of    func(docID string) string
	scope string
}

func globalScope() scopeBanks {
	return scopeBanks{name: "global", all: ccmemory.HarnessGlobalBanks(), of: ccmemory.HarnessGlobalBank, scope: ScopeUser}
}

func projectScope(dir string) scopeBanks {
	bank := ccmemory.HarnessProjectBank(dir)
	return scopeBanks{name: bank, all: []string{bank}, of: func(string) string { return bank }, scope: ScopeProject}
}

// plan diffs what a scope holds against what its banks hold, with the diff
// memory sync uses. An excluded project deletes everything.
func plan(banks scopeBanks, render string, old manifest, found scanResult, purge bool) bankPlan {
	p := bankPlan{scope: banks, old: old, hashes: map[string]string{}}
	desired, byKey := map[ccmemory.Key]string{}, map[ccmemory.Key]*document{}
	for _, d := range found.docs {
		key := ccmemory.Key{Bank: banks.of(d.id()), DocID: d.id()}
		var seen strings.Builder
		for _, s := range d.seen {
			seen.WriteString("\x00" + s.Harness + "\x00" + s.Path)
		}
		desired[key], byKey[key] = hashOf(render+"\x00"+d.sha+seen.String()), d
	}
	actual := map[ccmemory.Key]string{}
	for id, hash := range old.Rows {
		actual[ccmemory.Key{Bank: banks.of(id), DocID: id}] = hash
	}
	diff := ccmemory.DiffPlan(desired, actual, false)
	// A scan that found only private files did find files: their rows go.
	if purge || (len(found.docs) == 0 && found.private > 0) {
		diff = ccmemory.DiffPlan(nil, actual, true)
	}
	if found.failed {
		diff.DeletesWithheld = diff.DeletesWithheld || len(diff.Deletes) > 0
		diff.Deletes = nil
	}
	p.withheld = diff.DeletesWithheld
	next := manifest{Render: hashOf(render), Rows: maps.Clone(old.Rows), Files: found.files}
	if next.Rows == nil {
		next.Rows = map[string]string{}
	}
	if p.withheld && len(next.Files) == 0 {
		next.Files = old.Files
	}
	for _, key := range diff.Upserts {
		p.upserts = append(p.upserts, byKey[key])
		p.hashes[key.DocID] = desired[key]
		if _, ok := old.Rows[key.DocID]; ok {
			p.replace = append(p.replace, key.DocID)
		}
		next.Rows[key.DocID] = desired[key]
	}
	for _, key := range diff.Deletes {
		p.deletes = append(p.deletes, key.DocID)
		delete(next.Rows, key.DocID)
	}
	p.next = next
	return p
}

func (r *SyncResult) add(found scanResult, p bankPlan) {
	r.Paths += found.paths
	r.Documents += len(found.docs)
	r.Read += found.read
	r.Upserted += len(p.upserts)
	r.Deleted += len(p.deletes)
	r.replaced += len(p.replace)
	r.DeletesWithheld = r.DeletesWithheld || p.withheld
	for _, s := range found.skipped {
		r.Skipped = append(r.Skipped, Skipped{Path: memory.Redact(s.Path), Reason: s.Reason})
	}
	for _, d := range found.docs {
		r.ByKind[d.kind]++
		for _, h := range d.harnesses() {
			r.ByHarness[h]++
		}
	}
}

// apply writes the banks of each scope and then its manifest. An interrupted
// run leaves the old manifest, so the next one repeats the same writes: every
// upsert replaces by id.
func apply(ctx context.Context, root string, plans []bankPlan) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	mem, err := memory.OpenRoot(ctx, root)
	if err != nil {
		return err
	}
	defer mem.Close()
	for _, p := range plans {
		entries, ids, deletes := map[string][]memory.Entry{}, map[string][]string{}, map[string][]string{}
		for _, d := range p.upserts {
			entry, ok := rowFor(d, p.hashes[d.id()], p.scope.scope)
			if !ok {
				// The file changed or went away since the scan: the next run sees it.
				delete(p.next.Rows, d.id())
				delete(p.next.Files, memory.Redact(d.real))
				continue
			}
			bank := p.scope.of(d.id())
			entries[bank], ids[bank] = append(entries[bank], entry), append(ids[bank], d.id())
		}
		for _, id := range p.deletes {
			deletes[p.scope.of(id)] = append(deletes[p.scope.of(id)], id)
		}
		for _, bank := range p.scope.all {
			if err := ctx.Err(); err != nil {
				return err
			}
			bctx := context.WithoutCancel(ctx)
			if len(entries[bank]) > 0 {
				if _, err := mem.RetainReplacing(bctx, bank, entries[bank], ids[bank]); err != nil {
					return err
				}
			}
			if len(deletes[bank]) > 0 {
				if _, err := mem.DeleteDocuments(bctx, bank, deletes[bank]); err != nil {
					return err
				}
			}
		}
		if err := writeManifest(root, p.scope.name, p.next); err != nil {
			return err
		}
	}
	return nil
}

// rowFor maps one document to its row, reading the file when the scan did not.
func rowFor(d *document, hash, scope string) (memory.Entry, bool) {
	if d.text == nil {
		text, sha, err := readDocument(d.real)
		if err != nil || sha != d.sha {
			return memory.Entry{}, false
		}
		d.text = &text
	}
	// Name and description are repeated, so a match there outweighs one deep in
	// a long body.
	head := d.name + " - " + d.text.description
	content := fmt.Sprintf("[%s] %s\n%s\n%s\n%s\n%s", d.kind, head, head, head, d.text.scoping, d.text.body)
	seen := make([]any, len(d.seen))
	for i, s := range d.seen {
		seen[i] = map[string]any{"h": s.Harness, "p": s.Path}
	}
	id := d.id()
	return memory.Entry{
		ID:        id,
		Content:   content,
		Source:    rowSource,
		Timestamp: d.mtime,
		Metadata: map[string]any{
			"document_id": id,
			"kind":        d.kind,
			"name":        d.name,
			"scope":       scope,
			"description": d.text.description,
			"excerpt":     clean(d.text.body, excerptCap),
			"seen":        seen,
			"source_hash": hash,
		},
	}, true
}

func (m manifest) equal(o manifest) bool {
	return m.Render == o.Render && maps.Equal(m.Rows, o.Rows) && maps.Equal(m.Files, o.Files)
}

func manifestPath(root, bank string) string {
	return filepath.Join(root, manifestDir, bank+".json")
}

// readManifest returns what the banks of a scope hold. Without a usable
// manifest the rows are read from the banks; a bank that is gone holds nothing.
func readManifest(ctx context.Context, root string, banks scopeBanks) (manifest, error) {
	present := map[string]bool{}
	for _, bank := range banks.all {
		if exists(filepath.Join(root, "banks", bank+".jsonl")) {
			present[bank] = true
		}
	}
	if len(present) == 0 {
		return manifest{}, nil
	}
	var m manifest
	if data, err := os.ReadFile(manifestPath(root, banks.name)); err == nil && json.Unmarshal(data, &m) == nil {
		maps.DeleteFunc(m.Rows, func(id, _ string) bool { return !present[banks.of(id)] })
		return m, nil
	}
	mem, err := memory.OpenRoot(ctx, root)
	if err != nil {
		return manifest{}, err
	}
	defer mem.Close()
	m = manifest{Rows: map[string]string{}}
	for bank := range present {
		entries, _, err := mem.List(bank, 0, 0)
		if err != nil {
			return manifest{}, err
		}
		for _, e := range entries {
			hash, _ := e.Metadata["source_hash"].(string)
			m.Rows[e.ID] = hash
		}
	}
	return m, nil
}

// writeManifest replaces the manifest of bank through a temp file.
func writeManifest(root, bank string, m manifest) error {
	path := manifestPath(root, bank)
	data, err := json.Marshal(m)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), bank+".tmp-*")
	if err != nil {
		return err
	}
	_, err = tmp.Write(data)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}

func takeLock(root string, wait bool) (func(), error) {
	if err := os.MkdirAll(root, 0o755); err != nil {
		return nil, err
	}
	path := filepath.Join(root, lockFile)
	if wait {
		return flock.Lock(path)
	}
	release, err := flock.TryLock(path)
	if errors.Is(err, flock.ErrHeld) {
		return nil, ccmemory.ErrLockHeld
	}
	return release, err
}

// projectRoot is the project a directory belongs to: its worktree root, else
// the directory. The home directory, one above it and the config folders under
// it hold user-level files only, so they are no project.
func projectRoot(home, dir string) string {
	if dir == "" {
		return ""
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return ""
	}
	if root, ok := ccmemory.WorktreeRoot(dir); ok {
		dir = root
	}
	real, realHome := resolved(dir), resolved(home)
	if pathguard.Within(realHome, real) {
		return ""
	}
	for _, config := range []string{".claude", ".gemini", ".agents", ".config/opencode"} {
		if pathguard.Within(real, filepath.Join(realHome, config)) {
			return ""
		}
	}
	return dir
}

func resolved(path string) string {
	if r, err := filepath.EvalSymlinks(path); err == nil {
		return r
	}
	return path
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func hashOf(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}
