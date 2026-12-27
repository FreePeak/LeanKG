package harnessdocs

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/memory"
)

// fixture is an isolated user home with one project inside it.
type fixture struct {
	t       *testing.T
	home    string
	project string
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("LEANKG_HOME", "")
	t.Setenv("LEANKG_MEMORY_EXCLUDE_FILE", filepath.Join(home, "memory-exclude"))
	f := fixture{t: t, home: home, project: filepath.Join(home, "work", "proj")}
	f.mkdir("work/proj/.git")
	return f
}

func (f fixture) path(rel string) string { return filepath.Join(f.home, filepath.FromSlash(rel)) }

func (f fixture) mkdir(rel string) {
	f.t.Helper()
	if err := os.MkdirAll(f.path(rel), 0o755); err != nil {
		f.t.Fatal(err)
	}
}

func (f fixture) write(rel, content string) {
	f.t.Helper()
	f.mkdir(filepath.Dir(rel))
	if err := os.WriteFile(f.path(rel), []byte(content), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

func (f fixture) link(target, rel string) {
	f.t.Helper()
	f.mkdir(filepath.Dir(rel))
	if err := os.Symlink(target, f.path(rel)); err != nil {
		f.t.Fatal(err)
	}
}

func (f fixture) sync(dir string) SyncResult {
	f.t.Helper()
	res, err := Sync(context.Background(), SyncOptions{Home: f.home, ProjectDir: dir, Wait: true})
	if err != nil {
		f.t.Fatalf("Sync: %v", err)
	}
	return res
}

func (f fixture) open() *memory.Memory {
	f.t.Helper()
	mem, err := Open(context.Background(), f.home)
	if err != nil {
		f.t.Fatalf("Open: %v", err)
	}
	f.t.Cleanup(func() { _ = mem.Close() })
	return mem
}

func (f fixture) list(dir string) []Result {
	f.t.Helper()
	out, err := List(context.Background(), f.open(), Request{Home: f.home, Dir: dir})
	if err != nil {
		f.t.Fatalf("List: %v", err)
	}
	return out
}

func (f fixture) search(dir, query string) []Result {
	f.t.Helper()
	out, err := Search(context.Background(), f.open(), Request{Home: f.home, Dir: dir, Query: query, Limit: 20})
	if err != nil {
		f.t.Fatalf("Search: %v", err)
	}
	return out
}

// keys renders each result as "scope kind name harness,harness".
func keys(rs []Result) []string {
	out := make([]string, 0, len(rs))
	for _, r := range rs {
		out = append(out, r.Scope+" "+r.Kind+" "+r.Name+" "+strings.Join(r.Harnesses, ","))
	}
	slices.Sort(out)
	return out
}

func names(rs []Result) []string {
	out := make([]string, 0, len(rs))
	for _, r := range rs {
		out = append(out, r.Name)
	}
	slices.Sort(out)
	return out
}

func skillFile(name, desc, body string) string {
	return "---\nname: " + name + "\ndescription: " + desc + "\n---\n" + body + "\n"
}
