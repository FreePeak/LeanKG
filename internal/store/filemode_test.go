package store

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/FreePeak/LeanKG/internal/leankghome/modetest"
)

// A new store is its owner's alone: the database, its -wal and -shm, and every
// directory made for it. A folder that was already there keeps its mode.
func TestNewStoreIsReadableByItsOwnerOnly(t *testing.T) {
	modetest.PermissiveUmask(t)
	ctx := context.Background()
	chosen := t.TempDir()
	if err := os.Chmod(chosen, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{
		filepath.Join(chosen, "new", "dirs", "leankg.db"),
		filepath.Join(chosen, "leankg.db"),
	} {
		s, err := openSQLiteProject(ctx, path, RW, "p")
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = s.Close() }()
		if err := s.Migrate(ctx); err != nil {
			t.Fatal(err)
		}
		modetest.Want(t, 0o600, modetest.Database(path)...)
	}
	modetest.Want(t, 0o700, filepath.Join(chosen, "new"), filepath.Join(chosen, "new", "dirs"))
	modetest.Want(t, 0o755, chosen)
}

// An existing store that others can read is tightened only where LeanKG owns
// it, by a writer, and never by a reader.
func TestExistingStoreIsTightenedOnlyInLeanKGHome(t *testing.T) {
	modetest.PermissiveUmask(t)
	ctx := context.Background()
	for _, tc := range []struct {
		name  string
		named bool   // LEANKG_HOME names the folder
		sub   string // where the store is, under HOME
		file  fs.FileMode
		dir   fs.FileMode
	}{
		{name: "default home", sub: ".leankg", file: 0o600, dir: 0o700},
		{name: "home the user named", named: true, sub: "chosen", file: 0o600, dir: 0o755},
		{name: "project directory", sub: "project/.leankg", file: 0o644, dir: 0o755},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			dir := filepath.Join(home, tc.sub)
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("HOME", home)
			t.Setenv("LEANKG_HOME", "")
			if tc.named {
				t.Setenv("LEANKG_HOME", dir)
			}
			// What an older release left: SQLite's own 0644, held open so
			// that the -wal and -shm stay.
			path := filepath.Join(dir, "leankg.db")
			if _, err := openRaw(t, path).Exec(`CREATE TABLE old (x)`); err != nil {
				t.Fatal(err)
			}
			modetest.Want(t, 0o644, modetest.Database(path)...)

			reader, err := openSQLiteProject(ctx, path, RO, "p")
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = reader.Close() }()
			modetest.Want(t, 0o644, modetest.Database(path)...)
			modetest.Want(t, 0o755, dir)

			writer, err := openSQLiteProject(ctx, path, RW, "p")
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = writer.Close() }()
			modetest.Want(t, tc.file, modetest.Database(path)...)
			modetest.Want(t, tc.dir, dir)
		})
	}
}
