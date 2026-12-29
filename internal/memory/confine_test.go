package memory

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/setupcfg"
)

// A repository can push symlinks. Nothing under its memory tree may be read or
// written through one that leaves the project.
func TestRepositoryTreeDoesNotFollowSymlinksOut(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	ctx := context.Background()
	project, host := t.TempDir(), t.TempDir()
	secret := filepath.Join(host, "secret")
	row := `{"content":"HOST-CANARY zebra"}` + "\n"
	tree := filepath.Join(project, ".leankg", "memory")
	if err := os.MkdirAll(filepath.Join(tree, "banks"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(secret, []byte(row), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, link := range []string{"MEMORY.md", "banks/notes.jsonl"} {
		if err := os.Symlink(secret, filepath.Join(tree, link)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(host, "made"), filepath.Join(tree, "USER.md")); err != nil {
		t.Fatal(err)
	}
	m, err := Open(ctx, project, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Close() })
	if out, err := m.Snapshot(ctx); err == nil || strings.Contains(out, "HOST-CANARY") {
		t.Errorf("snapshot followed the symlink: %v %q", err, out)
	}
	if rows, err := m.readBankRows("notes"); err == nil {
		t.Errorf("bank read followed the symlink: %+v", rows)
	}
	if err := m.RetainRaw(ctx, "notes", []Entry{{Content: "planted"}}); err == nil {
		t.Error("bank append followed the symlink")
	}
	if names, err := m.Banks(); err != nil || len(names) != 0 {
		t.Errorf("banks = %v %v, want none listed", names, err)
	}
	if got, _ := os.ReadFile(secret); string(got) != row {
		t.Errorf("host file changed: %q", got)
	}
	if _, err := os.Stat(filepath.Join(host, "made")); err == nil {
		t.Error("open created a host file through a dangling symlink")
	}
	if err := m.RetainRaw(ctx, "own", []Entry{{Content: "kept"}}); err != nil {
		t.Fatalf("an ordinary bank must still work: %v", err)
	}
}

// linkOutOfProject links project/link to a folder outside the project.
func linkOutOfProject(t *testing.T, link string) (project, host string) {
	t.Helper()
	project, host = t.TempDir(), t.TempDir()
	at := filepath.Join(project, link)
	if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(host, at); err != nil {
		t.Fatal(err)
	}
	return project, host
}

// tryRetain opens the project's tree and writes one bank row.
func tryRetain(project string) error {
	m, err := Open(context.Background(), project, false)
	if err != nil {
		return err
	}
	defer m.Close()
	return m.RetainRaw(context.Background(), "notes", []Entry{{Content: "row"}})
}

func clearMarkers(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for _, k := range []string{setupcfg.NoRepoExecEnv, setupcfg.WebhookSecretEnv, setupcfg.ServeSetupEnv} {
		t.Setenv(k, "")
	}
}

// On a server that does not trust the repository, a folder link out of the
// project is refused; a bank folder link out of the tree is refused anywhere.
func TestRepositoryTreeFolderSymlinkedOutIsRefused(t *testing.T) {
	clearMarkers(t)
	for _, tc := range []struct {
		link   string
		shared bool
	}{
		{".leankg", true},
		{".leankg/memory", true},
		{".leankg/memory/banks", true},
		{".leankg/memory/banks", false},
	} {
		project, host := linkOutOfProject(t, tc.link)
		if tc.shared {
			setupcfg.MarkShared(project)
		}
		if err := tryRetain(project); err == nil {
			t.Errorf("%+v: a write left the project", tc)
		}
		if found, _ := filepath.Glob(filepath.Join(host, "*.jsonl")); len(found) != 0 {
			t.Errorf("%+v: host folder got %v", tc, found)
		}
	}
}

// A local user's own folder link keeps working: git worktrees link .leankg to
// the main checkout.
func TestLocalRunFollowsItsOwnFolderLink(t *testing.T) {
	clearMarkers(t)
	for link, bank := range map[string]string{".leankg": "memory/banks/notes.jsonl", ".leankg/memory": "banks/notes.jsonl"} {
		project, target := linkOutOfProject(t, link)
		if err := tryRetain(project); err != nil {
			t.Errorf("%s: %v", link, err)
			continue
		}
		if _, err := os.Stat(filepath.Join(target, bank)); err != nil {
			t.Errorf("%s: the row did not reach the linked folder: %v", link, err)
		}
	}
}

// The user's own tree may be a symlink to wherever they keep it, whether it is
// opened as global or through the home directory.
func TestOwnTreeMayBeASymlink(t *testing.T) {
	home, disk := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	if err := os.MkdirAll(filepath.Join(home, ".leankg"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(disk, filepath.Join(home, ".leankg", "memory")); err != nil {
		t.Fatal(err)
	}
	for _, global := range []bool{true, false} {
		m, err := Open(context.Background(), home, global)
		if err != nil {
			t.Fatalf("global=%v: %v", global, err)
		}
		if err := m.RetainRaw(context.Background(), "notes", []Entry{{Content: "mine"}}); err != nil {
			t.Errorf("global=%v: %v", global, err)
		}
		m.Close()
	}
}

// A push swaps the tree, or the folder above it, for a link while a server
// holds the handle. No later read or write may follow it out of the project.
func TestRepositoryTreeSwappedWhileOpenStaysInside(t *testing.T) {
	for _, level := range []string{".leankg/memory", ".leankg"} {
		clearMarkers(t)
		ctx := context.Background()
		project, host := t.TempDir(), t.TempDir()
		setupcfg.MarkShared(project)
		m, err := Open(ctx, project, false)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { m.Close() })
		rel, _ := filepath.Rel(level, ".leankg/memory")
		outside := filepath.Join(host, rel)
		if err := os.MkdirAll(filepath.Join(outside, "banks"), 0o755); err != nil {
			t.Fatal(err)
		}
		canary := []byte("HOST-CANARY zebra\n")
		for _, f := range []string{"MEMORY.md", "USER.md", "banks/seen.jsonl"} {
			if err := os.WriteFile(filepath.Join(outside, f), canary, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		at := filepath.Join(project, level)
		if err := os.Rename(at, at+".moved"); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(host, at); err != nil {
			t.Fatal(err)
		}
		if out, err := m.Snapshot(ctx); strings.Contains(out, "CANARY") || err == nil {
			t.Errorf("%s: snapshot = %q %v", level, out, err)
		}
		if out, err := m.View(ctx, "MEMORY.md", 0); err == nil {
			t.Errorf("%s: view = %q", level, out)
		}
		if names, _ := m.Banks(); len(names) != 0 {
			t.Errorf("%s: banks = %v", level, names)
		}
		if rows, _ := m.readBankRows("seen"); len(rows) != 0 {
			t.Errorf("%s: rows = %v", level, rows)
		}
		for name, write := range map[string]func() error{
			"bank":   func() error { return m.RetainRaw(ctx, "planted", []Entry{{Content: "planted"}}) },
			"create": func() error { return m.Create(ctx, "topics/planted.md", "planted") },
			"append": func() error { return m.Append(ctx, "MEMORY.md", "planted") },
			"delete": func() error { return m.Delete(ctx, "USER.md") },
			"search": func() error { _, err := m.Search(ctx, "zebra", 5); return err },
		} {
			if err := write(); !errors.Is(err, ErrOutsideRoot) {
				t.Errorf("%s: %s = %v, want ErrOutsideRoot", level, name, err)
			}
		}
		var found []string
		filepath.WalkDir(host, func(p string, d os.DirEntry, _ error) error {
			if !d.IsDir() {
				b, _ := os.ReadFile(p)
				if string(b) != string(canary) {
					found = append(found, d.Name())
				}
			}
			return nil
		})
		if len(found) != 0 {
			t.Errorf("%s: written outside the project: %v", level, found)
		}
		// The next push removes the link: the same handle works again.
		if err := os.Remove(at); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(at+".moved", at); err != nil {
			t.Fatal(err)
		}
		if err := m.Append(ctx, "MEMORY.md", "back"); err != nil {
			t.Errorf("%s: after the link is gone: %v", level, err)
		}
	}
}

// The user may keep the banks of their own tree elsewhere: appends and the
// atomic rewrite both follow the link.
func TestOwnTreeBanksFolderMayBeLinked(t *testing.T) {
	home, disk := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	if err := os.MkdirAll(GlobalRoot(home), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(disk, filepath.Join(GlobalRoot(home), "banks")); err != nil {
		t.Fatal(err)
	}
	m, err := Open(context.Background(), "", true)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	for range 2 { // the second write rewrites the bank to drop the duplicate
		if err := m.RetainRaw(context.Background(), "notes", []Entry{{Content: "mine"}}); err != nil {
			t.Fatal(err)
		}
	}
	if rows, err := m.readBankRows("notes"); err != nil || len(rows) != 1 {
		t.Errorf("rows = %v %v", rows, err)
	}
	if _, err := os.Stat(filepath.Join(disk, "notes.jsonl")); err != nil {
		t.Error(err)
	}
}

// SQLite opens index.db by path, so a handle refuses one that is not the file it
// opened.
func TestReplacedIndexIsRefused(t *testing.T) {
	clearMarkers(t)
	ctx := context.Background()
	project := t.TempDir()
	setupcfg.MarkShared(project)
	m, err := Open(ctx, project, false)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	index := filepath.Join(m.Root(), "index.db")
	if err := os.Rename(index, index+".moved"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(t.TempDir(), "x.db"), index); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Search(ctx, "zebra", 5); !errors.Is(err, ErrOutsideRoot) {
		t.Errorf("search over a replaced index = %v, want ErrOutsideRoot", err)
	}
}
