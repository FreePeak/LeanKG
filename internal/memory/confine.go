package memory

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/FreePeak/LeanKG/internal/leankghome"
	"github.com/FreePeak/LeanKG/internal/setupcfg"
)

// A memory tree inside a repository holds whatever was pushed to it, symlinks
// included, and a running server sees it change under its feet. So no file of
// the tree is checked and then opened: it is opened through an os.Root of the
// tree, which refuses a link out of it in the same step. Where the tree itself
// sits follows the same rule one level up: a repository that is not trusted
// (setupcfg.Distrust) has its tree opened through an os.Root of the repository.
// The user's own trees (global, LEANKG_HOME, the home directory) are theirs to
// lay out, symlinks and all.
//
// index.db is the one file SQLite opens by path; see checkIndex.

// treeInRepo is where a repository keeps its memory tree.
var treeInRepo = filepath.Join(".leankg", "memory")

// repositoryOf is the project a tree opened for projectDir must stay inside, or
// "" for the user's own tree.
func repositoryOf(projectDir string, global bool) string {
	if global {
		return ""
	}
	if home, err := os.UserHomeDir(); err == nil {
		a, aerr := os.Stat(home)
		b, berr := os.Stat(projectDir)
		if aerr == nil && berr == nil && os.SameFile(a, b) {
			return ""
		}
	}
	return projectDir
}

// Shared reports whether this is one of the user's own trees, which holds the
// banks of many repositories, rather than one repository's tree.
func (m *Memory) Shared() bool { return m.repo == "" }

// confinedToRepo reports whether the tree must be inside its repository. It is
// asked on every access: a server's gate can turn on while it runs.
func (m *Memory) confinedToRepo() bool { return m.repo != "" && setupcfg.Distrust(m.repo) != "" }

// makeTree creates the tree's folder when it is missing.
func (m *Memory) makeTree() error {
	if !m.confinedToRepo() {
		return os.MkdirAll(m.root, leankghome.DirMode)
	}
	if err := os.MkdirAll(m.repo, leankghome.DirMode); err != nil {
		return err
	}
	repo, err := os.OpenRoot(m.repo)
	if err != nil {
		return err
	}
	defer repo.Close()
	return confined(treeInRepo, repo.MkdirAll(treeInRepo, leankghome.DirMode))
}

// openDir opens the tree's folder as it stands now. A local run follows its
// user's own folder link.
func (m *Memory) openDir() (*os.Root, error) {
	if !m.confinedToRepo() {
		return os.OpenRoot(m.real)
	}
	repo, err := os.OpenRoot(m.repo)
	if err != nil {
		return nil, err
	}
	defer repo.Close()
	dir, err := repo.OpenRoot(treeInRepo)
	return dir, confined(treeInRepo, err)
}

// treeFS is what memory does to the files of a tree: *os.Root for a confined
// one, ownTree for the user's own.
type treeFS interface {
	OpenFile(name string, flag int, perm fs.FileMode) (*os.File, error)
	ReadFile(name string) ([]byte, error)
	Stat(name string) (fs.FileInfo, error)
	MkdirAll(name string, perm fs.FileMode) error
	Rename(oldName, newName string) error
	Remove(name string) error
	Close() error
}

// ownTree reaches the user's own tree by path: its links are the user's layout.
type ownTree string

func (t ownTree) at(name string) string { return filepath.Join(string(t), name) }

func (t ownTree) OpenFile(name string, flag int, perm fs.FileMode) (*os.File, error) {
	return os.OpenFile(t.at(name), flag, perm)
}
func (t ownTree) ReadFile(name string) ([]byte, error)         { return os.ReadFile(t.at(name)) }
func (t ownTree) Stat(name string) (fs.FileInfo, error)        { return os.Stat(t.at(name)) }
func (t ownTree) MkdirAll(name string, perm fs.FileMode) error { return os.MkdirAll(t.at(name), perm) }
func (t ownTree) Rename(a, b string) error                     { return os.Rename(t.at(a), t.at(b)) }
func (t ownTree) Remove(name string) error                     { return os.Remove(t.at(name)) }
func (t ownTree) Close() error                                 { return nil }

// files is how bank files, the core snapshot and the index rebuild reach the
// tree. The memory verbs on MEMORY.md, USER.md and topics use openDir instead:
// they follow no link out of any tree, the user's own included.
func (m *Memory) files() (treeFS, error) {
	if m.repo == "" {
		return ownTree(m.real), nil
	}
	dir, err := m.openDir()
	if err != nil {
		return nil, err
	}
	return dir, nil
}

// confined turns the refusal of an os.Root into ErrOutsideRoot. The standard
// library exports no value for it; the tests of this file pin its text.
func confined(rel string, err error) error {
	if err != nil && strings.Contains(err.Error(), "path escapes from parent") {
		return fmt.Errorf("%w: %q is a symlink out of the tree", ErrOutsideRoot, filepath.ToSlash(rel))
	}
	return err
}

// bankRel is the tree-relative path of one bank's JSONL.
func bankRel(bank string) string {
	return filepath.Join("banks", sanitizeBank(bank)+".jsonl")
}

// readFile is os.ReadFile of the tree file rel.
func (m *Memory) readFile(rel string) ([]byte, error) {
	tree, err := m.files()
	if err != nil {
		return nil, err
	}
	defer tree.Close()
	data, err := tree.ReadFile(rel)
	return data, confined(rel, err)
}

// statFile is os.Stat of the tree file rel.
func (m *Memory) statFile(rel string) (fs.FileInfo, error) {
	tree, err := m.files()
	if err != nil {
		return nil, err
	}
	defer tree.Close()
	fi, err := tree.Stat(rel)
	return fi, confined(rel, err)
}

// readDir lists the tree folder rel, leaving out whatever a symlink takes
// outside the tree (the folder itself included).
func (m *Memory) readDir(rel string) ([]os.DirEntry, error) {
	tree, err := m.files()
	if errors.Is(err, ErrOutsideRoot) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer tree.Close()
	dir, err := tree.OpenFile(rel, os.O_RDONLY, 0)
	if err != nil {
		if errors.Is(confined(rel, err), ErrOutsideRoot) {
			return nil, nil
		}
		return nil, err
	}
	defer dir.Close()
	entries, err := dir.ReadDir(-1)
	slices.SortFunc(entries, func(a, b os.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })
	if m.repo == "" {
		return entries, err
	}
	return slices.DeleteFunc(entries, func(e os.DirEntry) bool {
		if e.Type()&fs.ModeSymlink == 0 {
			return false
		}
		_, serr := tree.Stat(filepath.Join(rel, e.Name()))
		return serr != nil
	}), err
}

// inDir runs one operation on the memory file key through the tree's os.Root.
func (m *Memory) inDir(key string, do func(dir *os.Root) error) error {
	dir, err := m.openDir()
	if err != nil {
		return err
	}
	defer dir.Close()
	return confined(key, do(dir))
}

// readNote reads the memory file key.
func (m *Memory) readNote(key string) (data []byte, err error) {
	err = m.inDir(key, func(dir *os.Root) error {
		data, err = dir.ReadFile(key)
		return err
	})
	return data, err
}

// writeNote replaces the memory file key.
func (m *Memory) writeNote(key, content string) error {
	return m.inDir(key, func(dir *os.Root) error { return writeMemoryFile(dir, key, content) })
}

// indexNames are index.db and the files SQLite keeps beside it.
var indexNames = []string{"index.db", "index.db-wal", "index.db-shm", "index.db-journal"}

// checkIndexLinks refuses a repository tree whose index files lead out of it.
func (m *Memory) checkIndexLinks() error {
	if m.repo == "" {
		return nil
	}
	for _, name := range indexNames {
		if _, err := m.statFile(name); errors.Is(err, ErrOutsideRoot) {
			return err
		}
	}
	return nil
}

// checkIndex refuses a handle whose index.db is no longer the file in the tree.
// SQLite opens by path and cannot be handed an os.Root, so this one file is
// compared before each use. The one connection keeps the descriptors it opened,
// so a tree swapped after the comparison still receives nothing.
func (m *Memory) checkIndex() error {
	if !m.confinedToRepo() {
		return nil
	}
	now, err := m.statFile("index.db")
	if err != nil {
		return err
	}
	if !os.SameFile(now, m.index) {
		return fmt.Errorf("%w: index.db is not the file this handle opened; restart the server", ErrOutsideRoot)
	}
	return nil
}
