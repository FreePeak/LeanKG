package harnesssource

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"

	"github.com/FreePeak/LeanKG/internal/envfile"
	"github.com/FreePeak/LeanKG/internal/flock"
)

// Types of what a target held before a change.
const (
	priorNone = "none"
	priorLink = "link"
	priorFile = "file"
	priorDir  = "dir"
	priorMCP  = "entry"
)

// op is one change, written to the journal before it is made.
type op struct {
	Target string `json:"target"`
	Type   string `json:"prior"`
	Link   string `json:"link,omitempty"`   // prior link target
	Backup string `json:"backup,omitempty"` // copy of the prior file or folder
	// Harness and Name are set for an MCP entry, whose config file is never
	// copied: only the one entry is added or put back.
	Harness string   `json:"harness,omitempty"`
	Name    string   `json:"name,omitempty"`
	NewFile bool     `json:"new_file,omitempty"`
	Made    record   `json:"made"`
	Before  *record  `json:"before,omitempty"`
	Dirs    []string `json:"dirs,omitempty"` // folders the change created
}

type journal struct {
	Ops []op `json:"ops"`
}

// run is the writing side of one apply or undo.
type run struct {
	o   Options
	l   ledger
	dir string // journal folder, created with the first op
	j   journal
}

func (o Options) applies() string { return filepath.Join(o.StateDir, "applies") }

// lock keeps two writing runs apart.
func (o Options) lock() (func(), error) {
	if err := os.MkdirAll(o.StateDir, 0o700); err != nil {
		return nil, err
	}
	return flock.Lock(filepath.Join(o.StateDir, "lock"))
}

func writeRecords(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return envfile.WriteAtomic(path, string(data)+"\n", 0o600)
}

// journals are the journal folders, oldest first.
func (o Options) journals() ([]string, error) {
	entries, err := os.ReadDir(o.applies())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	var out []string
	for _, e := range entries {
		if _, err := strconv.Atoi(e.Name()); err == nil {
			out = append(out, filepath.Join(o.applies(), e.Name()))
		}
	}
	slices.Sort(out)
	return out, err
}

// open creates the journal folder of this run.
func (r *run) open() error {
	if r.dir != "" {
		return nil
	}
	old, err := r.o.journals()
	if err != nil {
		return err
	}
	next := 1
	if len(old) > 0 {
		last, _ := strconv.Atoi(filepath.Base(old[len(old)-1]))
		next = last + 1
	}
	dir := filepath.Join(r.o.applies(), fmt.Sprintf("%06d", next))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	r.dir = dir
	return nil
}

// Apply does the plan. Each target is changed on its own: a failure is kept in
// its step and the others go on. What was there is backed up and journalled
// first, so Undo or a second Apply repairs a run that stopped in the middle.
func Apply(o Options, adopt []string) (Plan, error) {
	if o.Manifest != "" {
		return Plan{}, errors.New("a separate manifest only previews: commit it to the source as " + ManifestName + " to apply it")
	}
	release, err := o.lock()
	if err != nil {
		return Plan{}, err
	}
	defer release()
	all, notes, sources, l, err := o.load()
	if err != nil {
		return Plan{}, err
	}
	p, err := o.plan(o.report(all, notes, sources, l), l, adopt)
	if err != nil {
		return p, err
	}
	r := &run{o: o, l: l}
	where := o.places(sources)
	for i := range p.Steps {
		s := &p.Steps[i]
		if s.Action == ActionBlocked || s.Action == ActionRefused {
			continue
		}
		// An earlier step may have changed this one, through a shared folder.
		res := s.Result
		state, _ := o.evaluate(s.it, &res, where, r.l)
		switch {
		case state == StateOK:
			s.Done = true
			continue
		case state != s.State:
			s.Error = "changed while applying: now " + state
			continue
		}
		if err := r.do(s.it, s.Target); err != nil {
			s.Error = err.Error()
			continue
		}
		s.Done = true
	}
	return p, nil
}

// do journals what is at target, puts the item there and records it.
func (r *run) do(it *item, target string) error {
	if it.server != nil {
		return r.doMCP(it, target)
	}
	change := op{Target: target, Type: priorNone, Dirs: missingDirs(filepath.Dir(target))}
	if before, ok := r.l.Targets[target]; ok {
		change.Before = &before
	}
	if it.Mode == ModeLink {
		change.Made = record{Link: it.From[0]}
	} else {
		change.Made = record{Hash: hashOf(it.content)}
	}
	if err := r.open(); err != nil {
		return err
	}
	mode := fs.FileMode(0o644)
	info, err := os.Lstat(target)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return err
	case info.Mode()&fs.ModeSymlink != 0:
		change.Type = priorLink
		if change.Link, err = os.Readlink(target); err != nil {
			return err
		}
	default:
		change.Type, change.Backup = priorFile, filepath.Join(r.dir, strconv.Itoa(len(r.j.Ops)))
		if info.IsDir() {
			change.Type = priorDir
		} else {
			mode = info.Mode().Perm()
		}
		if err := copyTree(target, change.Backup); err != nil {
			return fmt.Errorf("back up %s: %w", target, err)
		}
	}
	if err := r.note(change); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	if change.Type == priorDir {
		if err := os.RemoveAll(target); err != nil {
			return err
		}
	}
	if it.Mode == ModeLink {
		err = replaceWithLink(target, it.From[0])
	} else {
		err = envfile.WriteAtomic(target, string(it.content), mode)
	}
	if err != nil {
		return err
	}
	r.l.Targets[target] = change.Made
	return writeRecords(r.o.statePath(), r.l)
}

// note adds change to the journal on disk before it is made.
func (r *run) note(change op) error {
	r.j.Ops = append(r.j.Ops, change)
	return writeRecords(filepath.Join(r.dir, "journal.json"), r.j)
}

// replaceWithLink renames a new link over target.
func replaceWithLink(target, dest string) error {
	tmp := filepath.Join(filepath.Dir(target), ".leankg-link-"+filepath.Base(target))
	if err := os.Remove(tmp); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := os.Symlink(dest, tmp); err != nil {
		return err
	}
	if err := os.Rename(tmp, target); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// missingDirs are dir and the parents that do not exist yet, deepest first.
func missingDirs(dir string) []string {
	var out []string
	for !exists(dir) && filepath.Dir(dir) != dir {
		out = append(out, dir)
		dir = filepath.Dir(dir)
	}
	return out
}

// copyTree copies a file, link or folder, keeping modes and link targets.
func copyTree(from, to string) error {
	info, err := os.Lstat(from)
	if err != nil {
		return err
	}
	switch {
	case info.Mode()&fs.ModeSymlink != 0:
		dest, err := os.Readlink(from)
		if err != nil {
			return err
		}
		return os.Symlink(dest, to)
	case info.IsDir():
		if err := os.MkdirAll(to, 0o700); err != nil {
			return err
		}
		entries, err := os.ReadDir(from)
		if err != nil {
			return err
		}
		for _, e := range entries {
			if err := copyTree(filepath.Join(from, e.Name()), filepath.Join(to, e.Name())); err != nil {
				return err
			}
		}
		return os.Chmod(to, info.Mode().Perm())
	case info.Mode().IsRegular():
		data, err := os.ReadFile(from)
		if err != nil {
			return err
		}
		return envfile.WriteAtomic(to, string(data), info.Mode().Perm())
	}
	return fmt.Errorf("%s is not a file, folder or link", from)
}
