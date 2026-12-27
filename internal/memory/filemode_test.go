package memory

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/FreePeak/LeanKG/internal/leankghome/modetest"
)

// The index holds the text of every memory, so it is its owner's alone, in
// directories of the same kind. One an older release left is tightened in
// LeanKG's home and keeps its mode in a project.
func TestMemoryIndexIsReadableByItsOwnerOnly(t *testing.T) {
	modetest.PermissiveUmask(t)
	ctx := context.Background()
	userHome := t.TempDir()
	t.Setenv("HOME", userHome)
	t.Setenv("LEANKG_HOME", "")
	project := t.TempDir()
	if err := os.Chmod(project, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name  string
		root  string
		older fs.FileMode
	}{
		{name: "central", root: GlobalRoot(userHome), older: 0o600},
		{name: "project", root: filepath.Join(project, ".leankg", "memory"), older: 0o644},
	} {
		t.Run(tc.name, func(t *testing.T) {
			open := func() {
				t.Helper()
				m, err := OpenRoot(ctx, tc.root)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = m.Close() })
			}
			path := filepath.Join(tc.root, "index.db")

			open()
			modetest.Want(t, 0o600, modetest.Database(path)...)
			modetest.Want(t, 0o700, filepath.Dir(tc.root), tc.root, filepath.Join(tc.root, "topics"))

			modetest.Loosen(t, path)
			open()
			modetest.Want(t, tc.older, modetest.Database(path)...)
		})
	}
	modetest.Want(t, 0o755, project)
}
