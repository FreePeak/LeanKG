package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/harnessdocs"
)

// harnessVerbEnv is a temp HOME with one user skill and one project rule. The
// working directory is the project.
func harnessVerbEnv(t *testing.T) (home, project string) {
	t.Helper()
	home = shortTempDir(t)
	t.Setenv("HOME", home)
	t.Setenv("LEANKG_HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	project = filepath.Join(home, "work", "repo")
	for path, body := range map[string]string{
		filepath.Join(home, ".claude", "skills", "release", "SKILL.md"): "---\nname: release\ndescription: Cut a release.\n---\nsteps\n",
		filepath.Join(project, ".claude", "rules", "db.md"):             "database migrations are two steps\n",
		filepath.Join(project, ".git", "HEAD"):                          "ref: refs/heads/main\n",
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(project)
	return home, project
}

func runHarness(t *testing.T, args ...string) (int, string) {
	t.Helper()
	var code int
	out := captureStdout(t, func() {
		code = runVerb(context.Background(), append([]string{"harness"}, args...))
	})
	return code, out
}

func TestHarnessVerbsSyncListAndSearch(t *testing.T) {
	harnessVerbEnv(t)
	code, out := runHarness(t, "sync", "--json")
	var res harnessdocs.SyncResult
	if err := json.Unmarshal([]byte(out), &res); err != nil || code != 0 {
		t.Fatalf("sync: exit %d, %v: %s", code, err, out)
	}
	if res.Documents != 2 || res.Upserted != 2 || res.ByKind["skill"] != 1 || res.ByHarness["claude-code"] != 2 {
		t.Errorf("sync result = %+v", res)
	}
	if code, out := runHarness(t, "list", "--kind", "skill"); code != 0 || !strings.Contains(out, "release") || strings.Contains(out, "db.md") {
		t.Errorf("list: exit %d: %s", code, out)
	}
	code, out = runHarness(t, "search", "database", "migrations", "--limit", "3")
	if code != 0 || !strings.Contains(out, "~/work/repo/.claude/rules/db.md") || !strings.Contains(out, harnessdocs.DataNote) {
		t.Errorf("search: exit %d: %s", code, out)
	}
	if code, _ := runHarness(t, "search", "x", "--harness", "vim"); code == 0 {
		t.Error("an unknown harness was accepted")
	}
}

func TestHarnessVerbIsListedInUsage(t *testing.T) {
	if _, ok := verbs["harness"]; !ok {
		t.Fatal("harness is not a verb")
	}
	usage := captureStderr(t, usage)
	for _, want := range []string{"leankg harness sync", "leankg harness list", "leankg harness search"} {
		if !strings.Contains(usage, want) {
			t.Errorf("usage lacks %q", want)
		}
	}
}

func TestMemoryHookSyncsTheHarnessIndexOnSessionStartOnly(t *testing.T) {
	home, project := harnessVerbEnv(t)
	index := filepath.Join(home, ".leankg", "memory", "harness")

	setHookStdin(t, `{"hook_event_name":"SessionEnd","cwd":"`+project+`"}`, false)
	if code, stdout, stderr := runMemoryHook(t); code != 0 || stdout != "" || stderr != "" {
		t.Fatalf("SessionEnd: exit %d, %q, %q", code, stdout, stderr)
	}
	if _, err := os.Stat(index); !os.IsNotExist(err) {
		t.Fatalf("SessionEnd synced the harness index: %v", err)
	}

	start := `{"hook_event_name":"SessionStart","cwd":"` + project + `"}`
	sessionStart := func() {
		t.Helper()
		setHookStdin(t, start, false)
		// The harness loads its own files, so the hook injects none of them.
		if code, stdout, stderr := runMemoryHook(t); code != 0 || stdout != "" || stderr != "" {
			t.Fatalf("SessionStart: exit %d, %q, %q", code, stdout, stderr)
		}
	}
	// The first index is the user's `harness sync`; the hook keeps it fresh.
	sessionStart()
	if _, err := os.Stat(index); !os.IsNotExist(err) {
		t.Fatalf("the hook built a first index: %v", err)
	}
	if code, out := runHarness(t, "sync"); code != 0 {
		t.Fatalf("sync: %s", out)
	}
	if err := os.WriteFile(filepath.Join(project, "CLAUDE.md"), []byte("added later\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sessionStart()
	if code, out := runHarness(t, "list"); code != 0 || !strings.Contains(out, "CLAUDE") {
		t.Errorf("after the hook: exit %d: %s", code, out)
	}
}

func TestMemoryHookHarnessSyncFailsOpen(t *testing.T) {
	home, project := harnessVerbEnv(t)
	if os.Geteuid() == 0 {
		t.Skip("permission checks do not apply to root")
	}
	if code, out := runHarness(t, "sync"); code != 0 {
		t.Fatalf("sync: %s", out)
	}
	// An index that cannot be written any more.
	manifests := filepath.Join(home, ".leankg", "memory", "harness")
	if err := os.Chmod(manifests, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(manifests, 0o700) })
	if err := os.WriteFile(filepath.Join(project, "CLAUDE.md"), []byte("added\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	setHookStdin(t, `{"hook_event_name":"SessionStart","cwd":"`+project+`"}`, false)
	code, stdout, stderr := runMemoryHook(t)
	if code != 0 || stdout != "" || !strings.HasPrefix(stderr, "leankg memory hook: harness sync: ") || strings.Count(stderr, "\n") != 1 || strings.Contains(stderr, home) {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}
