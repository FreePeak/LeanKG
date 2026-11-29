package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/sessionlink/claudecode"
)

// The CLI arm of the isolation leak matrix. Five synthetic projects: N1 and N2
// are normal, I1 and I2 sit under one isolate line naming their common ancestor,
// E1 is excluded by a plain line. The matrix in internal/ccmemory covers the same
// fixture through the Go API; this file runs the real verbs and reads their stdout,
// stderr and restored files.
const (
	isoRoot       = "/synthetic/leak-root"
	isoOne        = isoRoot + "/iso-one"
	isoTwo        = isoRoot + "/iso-two"
	isoNormalOne  = "/synthetic/leak-normal-one"
	isoNormalTwo  = "/synthetic/leak-normal-two"
	isoExcluded   = "/synthetic/leak-excluded"
	isoMissingDir = "/synthetic/leak-missing-dir"
	isoProbe      = "leakprobe"
)

// isoProject is one synthetic project; gone marks a project with a memory that
// is deleted before the last sync, so the archive banks hold rows.
type isoProject struct {
	name, path string
	gone       bool
}

var isoProjects = []isoProject{
	{name: "N1", path: isoNormalOne, gone: true},
	{name: "N2", path: isoNormalTwo},
	{name: "I1", path: isoOne, gone: true},
	{name: "I2", path: isoTwo, gone: true},
	{name: "E1", path: isoExcluded},
}

// isoProtected are the projects whose canaries a foreign caller must never see.
var isoProtected = []string{"I1", "I2", "E1"}

// isoCaller is one --dir or --project choice. owner is empty for a directory
// with no project; the empty caller has no CLI spelling (--dir "" means cwd).
type isoCaller struct {
	name, dir, owner string
}

var isoCallers = []isoCaller{
	{name: "N1", dir: isoNormalOne, owner: "N1"},
	{name: "N2", dir: isoNormalTwo, owner: "N2"},
	{name: "I1", dir: isoOne, owner: "I1"},
	{name: "I2", dir: isoTwo, owner: "I2"},
	{name: "nonexistent", dir: isoMissingDir},
}

func (c isoCaller) foreign() []string {
	var out []string
	for _, p := range isoProtected {
		if p != c.owner {
			out = append(out, p)
		}
	}
	return out
}

func isoCanary(project, label string) string { return "CANARY-" + project + "-" + label }

var isoCanaryPattern = regexp.MustCompile(`CANARY-(N1|N2|I1|I2|E1)-[a-z]+`)

// isoLeaks returns each canary in text that belongs to one of the foreign projects,
// once. The canary is synthetic and may be named in a message; the memory text
// around it never is.
func isoLeaks(text string, foreign []string) []string {
	var out []string
	for _, c := range isoCanaryPattern.FindAllString(text, -1) {
		if slices.Contains(foreign, strings.Split(c, "-")[1]) && !slices.Contains(out, c) {
			out = append(out, c)
		}
	}
	return out
}

func assertIsoNoLeak(t *testing.T, caller, reader, text string, foreign []string) {
	t.Helper()
	for _, c := range isoLeaks(text, foreign) {
		t.Errorf("caller %s, reader %s: canary %s of a project the caller does not own leaked", caller, reader, c)
	}
}

// seedIsolationMatrix writes every kind for every project with the canary in the
// body, sets the exclude file, syncs through the CLI, deletes the gone memories and
// syncs again. It returns the Claude Code projects root.
func seedIsolationMatrix(t *testing.T) string {
	t.Helper()
	_, projects := memorySyncEnv(t)
	for _, p := range isoProjects {
		slug := claudecode.Slug(p.path)
		for _, label := range []string{"user", "feedback", "project", "reference"} {
			canary := isoCanary(p.name, label)
			writeMemoryDoc(t, projects, slug, strings.ToLower(canary)+".md", label, isoProbe+" synthetic note "+canary)
		}
		if p.gone {
			canary := isoCanary(p.name, "gone")
			writeMemoryDoc(t, projects, slug, strings.ToLower(canary)+".md", "project", isoProbe+" synthetic note "+canary)
		}
	}
	path := filepath.Join(t.TempDir(), "memory-exclude")
	if err := os.WriteFile(path, []byte("isolate "+isoRoot+"\n"+isoExcluded+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LEANKG_MEMORY_EXCLUDE_FILE", path)

	if code, out := runMemorySync(t); code != 0 {
		t.Fatalf("seed sync exit = %d\n%s", code, out)
	}
	for _, p := range isoProjects {
		if p.gone {
			canary := isoCanary(p.name, "gone")
			if err := os.Remove(filepath.Join(projects, claudecode.Slug(p.path), "memory", strings.ToLower(canary)+".md")); err != nil {
				t.Fatal(err)
			}
		}
	}
	if code, out := runMemorySync(t); code != 0 {
		t.Fatalf("sync after the deletions exit = %d\n%s", code, out)
	}
	return projects
}

// isoRestoredText returns the content of every file under root.
func isoRestoredText(t *testing.T, root string) string {
	t.Helper()
	var b strings.Builder
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		b.Write(data)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// TestMemoryIsolation runs the real memory verbs for every caller and checks that
// no foreign canary reaches stdout, stderr or a restored file.
func TestMemoryIsolation(t *testing.T) {
	seedIsolationMatrix(t)

	t.Run("sync json", func(t *testing.T) {
		code, out := runMemorySync(t, "--json")
		if code != 0 {
			t.Fatalf("exit = %d\n%s", code, out)
		}
		decodeSyncResult(t, out)
		// The sync summary carries counts and slugs only: no canary of any project.
		assertIsoNoLeak(t, "any", "memory sync --json", out, []string{"N1", "N2", "I1", "I2", "E1"})
	})

	for _, c := range isoCallers {
		for _, scope := range []string{"project", "global", "all"} {
			t.Run(fmt.Sprintf("recall %s scope=%s", c.name, scope), func(t *testing.T) {
				code, stdout, stderr := runMemoryRecall(t, isoProbe, "--scope", scope, "--dir", c.dir, "--json")
				if code != 0 {
					t.Fatalf("recall exit = %d\nstderr: %s", code, stderr)
				}
				reader := "memory recall --scope=" + scope
				assertIsoNoLeak(t, c.name, reader, stdout, c.foreign())
				assertIsoNoLeak(t, c.name, reader+" stderr", stderr, c.foreign())
			})
		}
	}

	for _, c := range isoCallers {
		for _, deleted := range []bool{false, true} {
			t.Run(fmt.Sprintf("restore %s deleted=%t", c.name, deleted), func(t *testing.T) {
				args := []string{"memory", "restore", "--into", t.TempDir(), "--json", "--project", claudecode.Slug(c.dir)}
				if deleted {
					args = append(args, "--deleted")
				}
				var code int
				stdout := captureStdout(t, func() { code = runVerb(t.Context(), args) })
				if code != 0 {
					t.Fatalf("restore exit = %d\n%s", code, stdout)
				}
				reader := fmt.Sprintf("memory restore --project deleted=%t", deleted)
				assertIsoNoLeak(t, c.name, reader, stdout, c.foreign())
				into := args[slices.Index(args, "--into")+1]
				assertIsoNoLeak(t, c.name, reader+" restored files", isoRestoredText(t, into), c.foreign())
			})
		}
	}

	t.Run("restore all projects", func(t *testing.T) {
		for _, deleted := range []bool{false, true} {
			into := t.TempDir()
			args := []string{"memory", "restore", "--into", into, "--json"}
			if deleted {
				args = append(args, "--deleted")
			}
			var code int
			stdout := captureStdout(t, func() { code = runVerb(t.Context(), args) })
			if code != 0 {
				t.Fatalf("restore exit = %d\n%s", code, stdout)
			}
			reader := fmt.Sprintf("memory restore (no project) deleted=%t", deleted)
			assertIsoNoLeak(t, "empty", reader, stdout, isoProtected)
			assertIsoNoLeak(t, "empty", reader+" restored files", isoRestoredText(t, into), isoProtected)
		}
	})

	t.Run("proof of life", func(t *testing.T) {
		_, stdout, _ := runMemoryRecall(t, isoProbe, "--scope", "project", "--dir", isoOne, "--json")
		for _, label := range []string{"user", "feedback", "project", "reference"} {
			if !strings.Contains(stdout, isoCanary("I1", label)) {
				t.Errorf("recall for I1 scope=project is missing %s; the positive control is empty", isoCanary("I1", label))
			}
		}
		_, stdout, _ = runMemoryRecall(t, isoProbe, "--scope", "project", "--dir", isoNormalOne, "--json")
		if !strings.Contains(stdout, isoCanary("N1", "project")) {
			t.Errorf("recall for N1 scope=project is missing %s", isoCanary("N1", "project"))
		}
	})
}
