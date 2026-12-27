package memory

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/FreePeak/LeanKG/internal/pathguard"
)

// A memory tree inside a repository holds whatever was pushed to it, symlinks
// included, so every file and folder below the tree stays inside the tree.
// Where the tree itself may sit is setupcfg's rule for repository links. The
// user's own trees (global, LEANKG_HOME, the home directory) are theirs to lay
// out, symlinks and all.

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

// file is the path of rel in the tree, refused when a repository tree would
// follow a symlink out of it, in the file or in any folder above it.
func (m *Memory) file(rel string) (string, error) {
	path := filepath.Join(m.real, rel)
	if m.repo != "" && pathguard.Escapes(path, m.real) {
		return "", linkOut(rel)
	}
	return path, nil
}

func linkOut(rel string) error {
	return fmt.Errorf("%w: %q is a symlink out of the tree", ErrOutsideRoot, filepath.ToSlash(rel))
}

// bankRel is the tree-relative path of one bank's JSONL.
func bankRel(bank string) string {
	return filepath.Join("banks", sanitizeBank(bank)+".jsonl")
}

// readFile is os.ReadFile of the tree file rel.
func (m *Memory) readFile(rel string) ([]byte, error) {
	path, err := m.file(rel)
	if err != nil {
		return nil, err
	}
	return os.ReadFile(path)
}

// readDir lists the tree folder rel, leaving out whatever a symlink takes
// outside the tree (the folder itself included).
func (m *Memory) readDir(rel string) ([]os.DirEntry, error) {
	path, err := m.file(rel)
	if errors.Is(err, ErrOutsideRoot) {
		return nil, nil
	}
	entries, err := os.ReadDir(path)
	return slices.DeleteFunc(entries, func(e os.DirEntry) bool {
		_, ferr := m.file(filepath.Join(rel, e.Name()))
		return ferr != nil
	}), err
}
