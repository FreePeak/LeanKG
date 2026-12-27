package harnessdocs

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/FreePeak/LeanKG/internal/pathguard"
	"github.com/FreePeak/LeanKG/internal/update"
)

// maxWalkDepth bounds the directories "**" descends into.
const maxWalkDepth = 8

// maxFileBytes is the largest file the index reads.
const maxFileBytes = 1 << 20

// walker expands the patterns of one scope. allowed are the resolved roots a
// file may resolve into; protected are the config folders no directory walk may
// contain, so a link to one of them (or to the home) cannot widen the walk.
type walker struct {
	allowed   []string
	protected []string
	emit      func(path string)
	skip      func(path, reason string)
	fail      func(path string, err error)
}

// absent reports an error that only says the path is not there.
func absent(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) || errors.Is(err, syscall.ELOOP)
}

// expand matches segs below dir. stack holds the resolved directories above.
func (w *walker) expand(dir string, segs []string, stack []string) {
	seg, rest := segs[0], segs[1:]
	switch {
	case seg == "**":
		w.recurse(dir, rest, stack)
	case seg == "*" || seg == versionSegment || strings.HasPrefix(seg, "*."):
		entries, resolved, ok := w.readDir(dir, stack)
		if !ok {
			return
		}
		if seg == versionSegment {
			entries = highestVersion(entries)
		}
		for _, e := range entries {
			path := filepath.Join(dir, e.Name())
			if len(rest) == 0 {
				if match, _ := filepath.Match(seg, e.Name()); match {
					w.file(path)
				}
				continue
			}
			if w.isDir(path, e) {
				w.expand(path, rest, append(stack, resolved))
			}
		}
	case len(rest) == 0:
		w.file(filepath.Join(dir, seg))
	default:
		w.expand(filepath.Join(dir, seg), rest, stack)
	}
}

// recurse matches rest in dir and every directory below it. A directory that
// holds a SKILL.md is one skill: nothing is searched inside it.
func (w *walker) recurse(dir string, rest []string, stack []string) {
	entries, resolved, ok := w.readDir(dir, stack)
	if !ok {
		return
	}
	skill := rest[len(rest)-1] == "SKILL.md"
	if skill && slices.ContainsFunc(entries, func(e fs.DirEntry) bool { return e.Name() == "SKILL.md" }) {
		w.file(filepath.Join(dir, "SKILL.md"))
		return
	}
	if !skill {
		w.expand(dir, rest, stack)
	}
	if len(stack) >= maxWalkDepth {
		return
	}
	for _, e := range entries {
		if e.Name() == "node_modules" || e.Name() == ".git" {
			continue
		}
		path := filepath.Join(dir, e.Name())
		if w.isDir(path, e) {
			w.recurse(path, rest, append(stack, resolved))
		}
	}
}

// readDir lists dir when its resolved form is a directory the walk may list.
func (w *walker) readDir(dir string, stack []string) ([]fs.DirEntry, string, bool) {
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		if !absent(err) {
			w.fail(dir, err)
		}
		return nil, "", false
	}
	if slices.Contains(stack, resolved) {
		return nil, "", false // a link cycle
	}
	if !w.within(resolved) {
		w.skip(dir, "directory link leaves the allowed root")
		return nil, "", false
	}
	for _, p := range w.protected {
		if pathguard.Within(p, resolved) {
			w.skip(dir, "directory link contains a whole config folder")
			return nil, "", false
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if !absent(err) {
			w.fail(dir, err)
		}
		return nil, "", false
	}
	return entries, resolved, true
}

// isDir reports whether the entry at path is a directory, following a link.
func (w *walker) isDir(path string, e fs.DirEntry) bool {
	if e.Type()&fs.ModeSymlink == 0 {
		return e.IsDir()
	}
	fi, err := os.Stat(path)
	return err == nil && fi.IsDir()
}

func (w *walker) within(resolved string) bool {
	return slices.ContainsFunc(w.allowed, func(root string) bool { return pathguard.Within(resolved, root) })
}

// file emits path when it exists.
func (w *walker) file(path string) {
	if _, err := os.Lstat(path); err != nil {
		if !absent(err) {
			w.fail(path, err)
		}
		return
	}
	w.emit(path)
}

// resolveFile returns the real path of a matched file and its stat. A link is
// followed only to a regular markdown file under an allowed root, so it can
// never reach a settings file, a token or a database.
func (w *walker) resolveFile(path string) (string, fs.FileInfo, error) {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", nil, err
	}
	if !w.within(resolved) {
		return "", nil, errSkip{"link leaves the allowed root"}
	}
	if !strings.EqualFold(filepath.Ext(resolved), ".md") {
		return "", nil, errSkip{"link to a file that is not markdown"}
	}
	fi, err := os.Stat(resolved)
	if err != nil {
		return "", nil, err
	}
	if !fi.Mode().IsRegular() {
		return "", nil, errSkip{"not a regular file"}
	}
	if fi.Size() > maxFileBytes {
		return "", nil, errSkip{fmt.Sprintf("over %d bytes", maxFileBytes)}
	}
	return resolved, fi, nil
}

// errSkip is a file left out on purpose, which is not a failed scan.
type errSkip struct{ reason string }

func (e errSkip) Error() string { return e.reason }

// highestVersion keeps the entry with the highest semantic version.
func highestVersion(entries []fs.DirEntry) []fs.DirEntry {
	var best fs.DirEntry
	for _, e := range entries {
		if _, err := update.Compare(e.Name(), e.Name()); err != nil || !strings.Contains(e.Name(), ".") {
			continue
		}
		if best == nil {
			best = e
			continue
		}
		if c, err := update.Compare(e.Name(), best.Name()); err == nil && c > 0 {
			best = e
		}
	}
	if best == nil {
		return nil
	}
	return []fs.DirEntry{best}
}
