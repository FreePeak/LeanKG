package dashboard

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/harnesssource"
)

func TestKnowledge(t *testing.T) {
	home, src := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("LEANKG_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	for name, body := range map[string]string{
		".git/HEAD":           "ref: refs/heads/main\n",
		"harness.yaml":        "version: 1\nentries:\n  - {kind: instruction, from: AGENTS.md, to: [claude-code]}\n  - {kind: skill, from: skills/rel, to: [claude-code, opencode]}\n",
		"AGENTS.md":           "# synthetic rules\n",
		"skills/rel/SKILL.md": "---\nname: rel\n---\ncut a release\n",
	} {
		p := filepath.Join(src, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	serve := func(dir string) *Server {
		srv, err := New(Options{Home: t.TempDir(), UserHome: home, Dirs: func() []string { return []string{dir} },
			Harness: &harnesssource.Options{Home: home, StateDir: filepath.Join(home, "state")}})
		if err != nil {
			t.Fatal(err)
		}
		return srv
	}
	const path = "/api/dashboard/v1/knowledge"
	got := getJSON(t, serve(src), path).(map[string]any)
	sameShape(t, "knowledge", contract(t, "knowledge"), any(got))
	items := map[string]any{}
	for _, it := range got["items"].([]any) {
		m := it.(map[string]any)
		items[m["kind"].(string)] = m["state"]
	}
	skill := items["skill"].(map[string]any)
	if skill["claude-code"] != "missing" || skill["opencode"] != "missing" {
		t.Errorf("skill state %v", skill)
	}
	if !strings.HasPrefix(got["command"].(string), "leankg harness apply --source ") || got["hint"] != "" {
		t.Errorf("command %q hint %q", got["command"], got["hint"])
	}
	none := getJSON(t, serve(t.TempDir()), path).(map[string]any)
	sameShape(t, "knowledge", contract(t, "knowledge"), any(none))
	if none["hint"] == "" || none["command"] != "" || len(none["sources"].([]any)) != 0 || len(none["items"].([]any)) != 0 {
		t.Errorf("no source is a normal state with a hint: %v", none)
	}
}
