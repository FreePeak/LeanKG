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

const mcpManifest = `version: 1
entries:
  - {kind: mcp, name: docs, command: [docs-server, --stdio], env: [DOCS_TOKEN], to: [claude-code, opencode, antigravity]}
  - {kind: mcp, name: hub, url: "https://example.invalid/mcp", token_env: HUB_TOKEN, to: [opencode]}
`

func TestHarnessMCPEntriesAndCanarySecrets(t *testing.T) {
	const canary = "CANARYsecretVALUE0123456789"
	home, src := harnessSourceEnv(t, mcpManifest)
	claude := filepath.Join(home, ".claude.json")
	original := `{"oauthAccount":{"token":"` + canary + `"},"mcpServers":{"other":{"command":"x","env":{"K":"` + canary + `"}}}}`
	if err := os.WriteFile(claude, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	opencode := filepath.Join(home, ".config", "opencode", "opencode.json")
	var all strings.Builder
	run := func(want int, args ...string) string {
		t.Helper()
		code, out := runHarness(t, args...)
		all.WriteString(out)
		if code != want {
			t.Fatalf("%v: exit %d, want %d: %s", args, code, want, out)
		}
		return out
	}
	if out := run(1, "status", "--source", src); !strings.Contains(out, "unsupported  antigravity") {
		t.Errorf("status: %s", out)
	}
	run(1, "status", "--source", src, "--json")
	run(1, "apply", "--source", src)
	run(0, "apply", "--source", src, "--yes")
	run(0, "status", "--source", src)
	for path, want := range map[string][]string{
		claude:   {`"docs"`, `"${DOCS_TOKEN}"`, `"other"`, canary},
		opencode: {`"{env:DOCS_TOKEN}"`, `"Bearer {env:HUB_TOKEN}"`, `"docs-server"`},
	} {
		data, err := os.ReadFile(path)
		for _, w := range want {
			if err != nil || !strings.Contains(string(data), w) {
				t.Errorf("%s lacks %s: %v", path, w, err)
			}
		}
	}
	// The records and journals never hold what a config file holds.
	_ = filepath.WalkDir(filepath.Join(home, ".leankg"), func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			data, _ := os.ReadFile(path)
			all.Write(data)
		}
		return nil
	})

	run(0, "undo")
	if data, err := os.ReadFile(claude); err != nil || strings.Contains(string(data), `"docs"`) || !strings.Contains(string(data), `"other"`) {
		t.Errorf("claude config after undo: %v", err)
	}
	if _, err := os.Lstat(opencode); err == nil {
		t.Error("undo left the config file it created")
	}

	// A foreign entry of the same name is never replaced, and a broken config
	// is reported without its content.
	if err := os.WriteFile(claude, []byte(`{"mcpServers":{"docs":{"command":"`+canary+`"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if out := run(1, "apply", "--source", src, "--yes", "--harness", "claude-code"); !strings.Contains(out, "refused") && !strings.Contains(out, "needs --adopt") {
		t.Errorf("foreign entry: %s", out)
	}
	if data, _ := os.ReadFile(claude); !strings.Contains(string(data), canary) {
		t.Error("a foreign MCP entry was replaced")
	}
	if err := os.WriteFile(claude, []byte(`{"x":"`+canary), 0o600); err != nil {
		t.Fatal(err)
	}
	run(2, "status", "--source", src, "--harness", "claude-code")
	if strings.Contains(all.String(), canary) {
		t.Errorf("a canary secret reached the output or the state folder")
	}
}

// A manifest kept outside the repository previews it; only a committed one is
// applied.
func TestHarnessManifestFlagPreviewsOnly(t *testing.T) {
	home, src := harnessSourceEnv(t, "version: 1\nentries: []\n")
	draft := filepath.Join(home, "draft.yaml")
	if err := os.WriteFile(draft, []byte(oneRule), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, out := runHarness(t, "status", "--source", src, "--manifest", draft); code != 1 || !strings.Contains(out, "rules/db.md") {
		t.Errorf("status --manifest: exit %d: %s", code, out)
	}
	if code, out := runHarness(t, "apply", "--source", src, "--manifest", draft); code != 1 || !strings.Contains(out, "create") {
		t.Errorf("plan --manifest: exit %d: %s", code, out)
	}
	if code, out := runHarness(t, "apply", "--source", src, "--manifest", draft, "--yes"); code != 2 {
		t.Errorf("apply --manifest --yes: exit %d: %s", code, out)
	}
	if _, err := os.Lstat(filepath.Join(home, ".claude")); err == nil {
		t.Error("a preview wrote")
	}
}
