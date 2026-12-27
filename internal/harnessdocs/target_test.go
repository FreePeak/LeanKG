package harnessdocs

import (
	"path/filepath"
	"testing"
)

func TestTargetComesFromTheSourcesTable(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	home := t.TempDir()
	for _, c := range []struct{ harness, kind, name, want string }{
		{HarnessClaude, KindInstruction, "", ".claude/CLAUDE.md"},
		{HarnessClaude, KindRule, "db", ".claude/rules/db.md"},
		{HarnessClaude, KindSkill, "rel", ".claude/skills/rel"},
		{HarnessOpenCode, KindInstruction, "", ".config/opencode/AGENTS.md"},
		{HarnessOpenCode, KindSkill, "rel", ".config/opencode/skills/rel"},
		{HarnessOpenCode, KindAgent, "a", ".config/opencode/agents/a.md"},
		{HarnessOpenCode, KindCommand, "c", ".config/opencode/commands/c.md"},
		{HarnessOpenCode, KindRule, "db", ""},
		{HarnessAntigravity, KindInstruction, "", ".gemini/GEMINI.md"},
		{HarnessAntigravity, KindRule, "db", ".gemini/config/rules/db.md"},
		{HarnessAntigravity, KindSkill, "rel", ".gemini/config/skills/rel"},
		{HarnessAntigravity, KindCommand, "c", ""},
		{HarnessShared, KindSkill, "rel", ".agents/skills/rel"},
		{HarnessShared, KindRule, "db", ""},
	} {
		got, root, ok := Target(home, c.harness, c.kind, c.name)
		want := ""
		if c.want != "" {
			want = filepath.Join(home, filepath.FromSlash(c.want))
		}
		if got != want || ok != (c.want != "") {
			t.Errorf("Target(%s, %s, %s) = %q, %v, want %q", c.harness, c.kind, c.name, got, ok, want)
		}
		if ok && (root == "" || root == home) {
			t.Errorf("Target(%s, %s): root %q is not a config folder", c.harness, c.kind, root)
		}
	}
}
