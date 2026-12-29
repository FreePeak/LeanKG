package harnesssource

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// write creates the files under root, a value ending in "/" being a folder.
func write(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, body := range files {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// repo is a source repository with one instruction, rule and skill.
func repo(t *testing.T, manifest string) string {
	t.Helper()
	dir := t.TempDir()
	write(t, dir, map[string]string{
		".git/HEAD":            "ref: refs/heads/main\n",
		ManifestName:           manifest,
		"AGENTS.md":            "# rules for all\n",
		"rules/db.md":          "migrations take two steps\n",
		"skills/rel/SKILL.md":  "---\nname: rel\n---\ncut a release\n",
		"skills/rel/run.sh":    "echo\n",
		"auth.json":            "{}",
		"notes/not-a-skill.md": "x\n",
	})
	return dir
}

const fullManifest = `version: 1
entries:
  - {kind: instruction, from: AGENTS.md, to: [claude-code, opencode, antigravity]}
  - {kind: rule, from: rules/db.md, to: [claude-code, opencode, antigravity]}
  - {kind: skill, from: skills/rel, to: [claude-code, opencode, antigravity, shared]}
`

func TestLoadAcceptsAManifest(t *testing.T) {
	src, err := Load(repo(t, fullManifest))
	if err != nil {
		t.Fatal(err)
	}
	if len(src.Entries) != 3 || src.Entries[2].Name != "rel" || src.Entries[1].Name != "db" {
		t.Errorf("entries = %+v", src.Entries)
	}
}

func TestLoadRefuses(t *testing.T) {
	const canary = "ghp_CANARY0123456789abcdefghijklmnopqrstuv"
	head := "version: 1\nentries:\n  - "
	for name, manifest := range map[string]string{
		"version":         "version: 2\nentries: []\n",
		"dotdot":          head + "{kind: rule, from: ../x.md, to: [claude-code]}\n",
		"inner dotdot":    head + "{kind: rule, from: rules/../rules/db.md, to: [claude-code]}\n",
		"absolute":        head + "{kind: rule, from: /etc/x.md, to: [claude-code]}\n",
		"missing":         head + "{kind: rule, from: rules/none.md, to: [claude-code]}\n",
		"not markdown":    head + "{kind: rule, from: auth.json, to: [claude-code]}\n",
		"not a skill":     head + "{kind: skill, from: notes, to: [claude-code]}\n",
		"copied skill":    head + "{kind: skill, from: skills/rel, to: [claude-code], mode: copy}\n",
		"harness":         head + "{kind: rule, from: rules/db.md, to: [vim]}\n",
		"kind":            head + "{kind: hook, from: rules/db.md, to: [claude-code]}\n",
		"mode":            head + "{kind: rule, from: rules/db.md, to: [claude-code], mode: hardlink}\n",
		"unknown field":   head + "{kind: rule, from: rules/db.md, to: [claude-code], target: /tmp/x}\n",
		"env literal":     head + "{kind: mcp, name: s, command: [s], env: [" + canary + "], to: [opencode]}\n",
		"env map":         head + "{kind: mcp, name: s, command: [s], env: {TOKEN: " + canary + "}, to: [opencode]}\n",
		"arg literal":     head + "{kind: mcp, name: s, command: [s, --token=" + canary + "], to: [opencode]}\n",
		"url userinfo":    head + "{kind: mcp, name: s, url: 'https://u:" + canary + "@example.invalid/mcp', to: [opencode]}\n",
		"url query":       head + "{kind: mcp, name: s, url: 'https://example.invalid/mcp?key=" + canary + "', to: [opencode]}\n",
		"token literal":   head + "{kind: mcp, name: s, url: 'https://example.invalid/mcp', token_env: " + canary + ", to: [opencode]}\n",
		"duplicate":       head + "{kind: rule, from: rules/db.md, to: [claude-code]}\n  - {kind: rule, from: rules/db.md, to: [claude-code]}\n",
		"yaml with value": "version: " + canary + "\n",
	} {
		_, err := Load(repo(t, manifest))
		if err == nil {
			t.Errorf("%s: accepted", name)
		} else if strings.Contains(err.Error(), "CANARY") {
			t.Errorf("%s: the error repeats the value: %v", name, err)
		}
	}
}

func TestLoadRefusesASourceOutsideGitAndALinkOutOfIt(t *testing.T) {
	plain := t.TempDir()
	write(t, plain, map[string]string{ManifestName: "version: 1\nentries: []\n"})
	if _, err := Load(plain); err == nil {
		t.Error("a folder outside a git work tree was accepted")
	}
	dir := repo(t, "version: 1\nentries:\n  - {kind: rule, from: rules/out.md, to: [claude-code]}\n")
	outside := filepath.Join(t.TempDir(), "secret.md")
	write(t, filepath.Dir(outside), map[string]string{"secret.md": "x"})
	if err := os.Symlink(outside, filepath.Join(dir, "rules", "out.md")); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(dir); err == nil {
		t.Error("a link that leaves the repository was accepted")
	}
}
