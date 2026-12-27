package memory

import (
	"context"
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
