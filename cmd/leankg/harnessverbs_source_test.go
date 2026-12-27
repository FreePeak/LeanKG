package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/harnesssource"
)

// harnessSourceEnv is a temp HOME and a source repository with manifest.
func harnessSourceEnv(t *testing.T, manifest string) (home, src string) {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("LEANKG_HOME", filepath.Join(home, ".leankg"))
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	src = filepath.Join(home, "src")
	for path, body := range map[string]string{
		".git/HEAD":    "ref: refs/heads/main\n",
		"harness.yaml": manifest,
		"rules/db.md":  "migrations take two steps\n",
	} {
		full := filepath.Join(src, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return home, src
}

const oneRule = "version: 1\nentries:\n  - {kind: rule, from: rules/db.md, to: [claude-code]}\n"

func TestHarnessStatusVerb(t *testing.T) {
	_, src := harnessSourceEnv(t, oneRule)
	code, out := runHarness(t, "status", "--source", src)
	if code != 1 || !strings.Contains(out, "missing") || !strings.Contains(out, "rules/db.md") {
		t.Errorf("status: exit %d: %s", code, out)
	}
	code, out = runHarness(t, "status", "--source", src, "--json")
	var rep harnesssource.Report
	if err := json.Unmarshal([]byte(out), &rep); err != nil || code != 1 || len(rep.Results) != 1 {
		t.Errorf("status --json: exit %d, %v: %s", code, err, out)
	}
	if code, out := runHarness(t, "status", "--source", t.TempDir()); code != 2 {
		t.Errorf("status of no repository: exit %d: %s", code, out)
	}
}

func TestHarnessApplyVerbPlansThenApplies(t *testing.T) {
	home, src := harnessSourceEnv(t, oneRule)
	target := filepath.Join(home, ".claude", "rules", "db.md")
	code, out := runHarness(t, "apply", "--source", src)
	if code != 1 || !strings.Contains(out, "create") || !strings.Contains(out, "nothing written") {
		t.Errorf("plan: exit %d: %s", code, out)
	}
	if _, err := os.Lstat(target); err == nil {
		t.Fatal("apply without --yes wrote")
	}
	if code, out := runHarness(t, "apply", "--source", src, "--yes"); code != 0 {
		t.Fatalf("apply --yes: exit %d: %s", code, out)
	}
	if code, out := runHarness(t, "status", "--source", src); code != 0 {
		t.Errorf("status after apply: exit %d: %s", code, out)
	}
}

func TestHarnessUndoVerbRestoresAnAdoptedFile(t *testing.T) {
	home, src := harnessSourceEnv(t, oneRule)
	target := filepath.Join(home, ".claude", "rules", "db.md")
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, out := runHarness(t, "apply", "--source", src, "--yes"); code != 1 || !strings.Contains(out, "needs --adopt") {
		t.Errorf("apply: exit %d: %s", code, out)
	}
	if code, out := runHarness(t, "apply", "--source", src, "--yes", "--adopt", target); code != 0 {
		t.Fatalf("apply --adopt: exit %d: %s", code, out)
	}
	if code, out := runHarness(t, "undo"); code != 0 || !strings.Contains(out, "restore") {
		t.Errorf("undo: exit %d: %s", code, out)
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != "mine\n" {
		t.Errorf("target after undo = %q, %v", data, err)
	}
}
