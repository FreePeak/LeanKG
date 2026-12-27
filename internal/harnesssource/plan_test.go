package harnesssource

import (
	"path/filepath"
	"testing"
)

func actions(t *testing.T, opts Options, p Plan) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, s := range p.Steps {
		rel, _ := filepath.Rel(opts.Home, s.Target)
		out[filepath.ToSlash(rel)] = s.Action
	}
	return out
}

func TestPlanListsChangesAndWritesNothing(t *testing.T) {
	home, _, opts := fixture(t, fullManifest)
	write(t, home, map[string]string{".config/opencode/AGENTS.md": "mine\n"})
	link(t, filepath.Join(home, "gone"), filepath.Join(home, ".claude", "rules", "db.md"))
	before := snapshot(t, home)
	p, err := NewPlan(opts, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := actions(t, opts, p)
	for target, want := range map[string]string{
		".claude/CLAUDE.md":          ActionCreate,
		".config/opencode/AGENTS.md": ActionBlocked,
		".claude/rules/db.md":        ActionBlocked, // a broken link LeanKG did not make
	} {
		if got[target] != want {
			t.Errorf("%s = %q, want %q", target, got[target], want)
		}
	}
	adopted := filepath.Join(home, ".config", "opencode", "AGENTS.md")
	if p, err = NewPlan(opts, []string{adopted}); err != nil || actions(t, opts, p)[".config/opencode/AGENTS.md"] != ActionAdopt {
		t.Errorf("adopt: %v %v", err, p.Steps)
	}
	if _, err := NewPlan(opts, []string{filepath.Join(home, "elsewhere")}); err == nil {
		t.Error("--adopt of a path that is no target was accepted")
	}
	if snapshot(t, home) != before {
		t.Error("planning wrote something")
	}
}
