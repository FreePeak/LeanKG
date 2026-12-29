package harnesssource

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/FreePeak/LeanKG/internal/envfile"
)

// Actions of an undo.
const (
	ActionRemove  = "remove"  // the apply created it
	ActionRestore = "restore" // put back what was there
	ActionKept    = "kept"    // changed since the apply: left as it is
)

// Undo reverses the last apply that changed something. A target changed since
// is left alone and stays in the journal. With no journal there are no steps.
func Undo(o Options) (Plan, error) {
	p := Plan{Steps: []Step{}}
	release, err := o.lock()
	if err != nil {
		return p, err
	}
	defer release()
	all, err := o.journals()
	if err != nil || len(all) == 0 {
		return p, err
	}
	l, err := o.readLedger()
	if err != nil {
		return p, err
	}
	r := &run{o: o, l: l, dir: all[len(all)-1]}
	data, err := os.ReadFile(filepath.Join(r.dir, "journal.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return p, os.RemoveAll(r.dir) // nothing was journalled, so nothing changed
	}
	if err == nil {
		err = json.Unmarshal(data, &r.j)
	}
	if err != nil {
		return p, fmt.Errorf("read the journal in %s: %w", r.dir, err)
	}
	var left []op
	for _, change := range slices.Backward(r.j.Ops) {
		step := Step{Action: ActionRestore, Result: Result{Target: change.Target, Harness: change.Harness, Name: change.Name}}
		if change.Type == priorNone {
			step.Action = ActionRemove
		}
		reverse := r.undoFile
		if change.Name != "" {
			reverse, step.Kind = r.undoMCP, KindMCP
		}
		switch done, err := reverse(change); {
		case err != nil:
			step.Error = err.Error()
		case !done:
			step.Action, step.Detail = ActionKept, "changed since the apply"
		default:
			step.Done = true
			key := change.Target
			if change.Name != "" {
				key = mcpKey(change.Harness, change.Name)
			}
			if change.Before == nil {
				delete(r.l.Targets, key)
			} else {
				r.l.Targets[key] = *change.Before
			}
			if err := writeRecords(o.statePath(), r.l); err != nil {
				return p, err
			}
			for _, dir := range change.Dirs {
				_ = os.Remove(dir) // stays when something else is in it now
			}
		}
		p.Steps = append(p.Steps, step)
		if !step.Done {
			left = append(left, change)
		}
	}
	if len(left) == 0 {
		return p, os.RemoveAll(r.dir)
	}
	slices.Reverse(left)
	return p, writeRecords(filepath.Join(r.dir, "journal.json"), journal{Ops: left})
}

// undoFile puts back what change replaced. It is false, and writes nothing,
// when the target holds neither what the apply made nor what was there before.
func (r *run) undoFile(change op) (bool, error) {
	target := change.Target
	now, err := digest(target)
	if err != nil {
		return false, err
	}
	var was string
	switch change.Type {
	case priorLink:
		was = "link " + change.Link
	case priorFile, priorDir:
		if was, err = digest(change.Backup); err != nil {
			return false, err
		}
	}
	made := "link " + change.Made.Link
	if change.Made.Link == "" {
		made = "file " + change.Made.Hash
	}
	switch {
	case now == was:
		return true, nil // the change was never made
	case now != "" && now != made && !strings.HasPrefix(now, made+" "):
		return false, nil
	}
	switch change.Type {
	case priorNone:
		return true, os.Remove(target)
	case priorLink:
		return true, replaceWithLink(target, change.Link)
	}
	info, err := os.Lstat(change.Backup)
	if err != nil {
		return false, err
	}
	if change.Type == priorFile {
		data, err := os.ReadFile(change.Backup)
		if err != nil {
			return false, err
		}
		return true, envfile.WriteAtomic(target, string(data), info.Mode().Perm())
	}
	tmp := filepath.Join(filepath.Dir(target), ".leankg-dir-"+filepath.Base(target))
	if err := os.RemoveAll(tmp); err != nil {
		return false, err
	}
	if err := copyTree(change.Backup, tmp); err != nil {
		return false, err
	}
	if err := os.Remove(target); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	return true, os.Rename(tmp, target)
}

// digest describes what is at path, to compare two states of it: empty for
// nothing, else the link target, or the hash of a file or folder with its mode.
func digest(path string) (string, error) {
	info, err := os.Lstat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "", nil
	case err != nil:
		return "", err
	case info.Mode()&fs.ModeSymlink != 0:
		dest, err := os.Readlink(path)
		return "link " + dest, err
	case info.IsDir():
		entries, err := os.ReadDir(path)
		if err != nil {
			return "", err
		}
		var b strings.Builder
		for _, e := range entries {
			sub, err := digest(filepath.Join(path, e.Name()))
			if err != nil {
				return "", err
			}
			b.WriteString(e.Name() + "\x00" + sub + "\x00")
		}
		return fmt.Sprintf("dir %s %o", hashOf([]byte(b.String())), info.Mode().Perm()), nil
	}
	data, err := os.ReadFile(path)
	return fmt.Sprintf("file %s %o", hashOf(data), info.Mode().Perm()), err
}
