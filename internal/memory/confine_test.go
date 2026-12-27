package memory

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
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

func TestRepositoryTreeFolderSymlinkedOutIsRefused(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for _, link := range []string{".leankg", ".leankg/memory", ".leankg/memory/banks"} {
		project, host := t.TempDir(), t.TempDir()
		at := filepath.Join(project, link)
		if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(host, at); err != nil {
			t.Fatal(err)
		}
		m, err := Open(context.Background(), project, false)
		if err == nil {
			err = m.RetainRaw(context.Background(), "notes", []Entry{{Content: "planted"}})
			m.Close()
		}
		if err == nil {
			t.Errorf("%s: a write left the project", link)
		}
		if found, _ := filepath.Glob(filepath.Join(host, "*.jsonl")); len(found) != 0 {
			t.Errorf("%s: host folder got %v", link, found)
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
