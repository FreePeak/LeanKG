package harnesssource

import (
	"os"
	"path/filepath"
	"testing"
)

func undo(t *testing.T, opts Options) Plan {
	t.Helper()
	p, err := Undo(opts)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// Every kind of thing a target may already hold comes back as it was: bytes,
// mode, link target and folder.
func TestAdoptBacksUpAndUndoRestoresEverything(t *testing.T) {
	home, _, opts := fixture(t, fullManifest)
	opts.StateDir = t.TempDir()
	write(t, home, map[string]string{
		".config/opencode/AGENTS.md":   "mine\n",
		".claude/skills/rel/SKILL.md":  "my own skill\n",
		".claude/skills/rel/bin/go.sh": "#!/bin/sh\n",
	})
	private := filepath.Join(home, ".config", "opencode", "AGENTS.md")
	skill := filepath.Join(home, ".claude", "skills", "rel")
	broken := filepath.Join(home, ".claude", "rules", "db.md")
	foreign := filepath.Join(home, ".gemini", "GEMINI.md")
	for path, mode := range map[string]os.FileMode{private: 0o600, filepath.Join(skill, "bin", "go.sh"): 0o755} {
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
	}
	link(t, "SKILL.md", filepath.Join(skill, "alias"))
	link(t, "/nowhere/db.md", broken)
	link(t, private, foreign)
	before := snapshot(t, home)

	p := apply(t, opts, private, skill, broken, foreign)
	if p.ExitCode() != 0 {
		t.Fatalf("apply --adopt: %+v", p.Steps)
	}
	inSync(t, opts)
	if got := undo(t, opts); got.ExitCode() != 0 || len(got.Steps) != len(p.Steps) {
		t.Fatalf("undo: %+v", got.Steps)
	}
	if after := snapshot(t, home); after != before {
		t.Errorf("undo did not restore.\nbefore:\n%s\nafter:\n%s", before, after)
	}
	if got := undo(t, opts); len(got.Steps) != 0 {
		t.Errorf("a second undo: %+v", got.Steps)
	}
}

func TestUndoRestoresTheLastApplyAndKeepsLaterEdits(t *testing.T) {
	home, src, opts := fixture(t, copyManifest)
	apply(t, opts)
	copied := filepath.Join(home, ".config", "opencode", "AGENTS.md")
	first := read(t, copied)
	write(t, src, map[string]string{"AGENTS.md": "# changed\n"})
	apply(t, opts)
	undo(t, opts)
	if read(t, copied) != first {
		t.Errorf("undo of an update: %s", read(t, copied))
	}
	if got := states(t, opts)[".config/opencode/AGENTS.md"]; got != StateStale {
		t.Errorf("after that undo = %q", got)
	}
	// An edit made after the apply is not thrown away.
	write(t, home, map[string]string{".config/opencode/AGENTS.md": "hand edit\n"})
	p := undo(t, opts)
	if p.ExitCode() != 1 || read(t, copied) != "hand edit\n" {
		t.Errorf("undo over an edit: %+v", p.Steps)
	}
}

// A run that stopped after the journal was written and before the change was
// made is still undone cleanly.
func TestUndoAfterAnInterruptedApply(t *testing.T) {
	home, _, opts := fixture(t, copyManifest)
	opts.StateDir = t.TempDir()
	before := snapshot(t, home)
	apply(t, opts)
	if err := os.Remove(filepath.Join(home, ".claude", "rules", "db.md")); err != nil {
		t.Fatal(err)
	}
	if p := undo(t, opts); p.ExitCode() != 0 {
		t.Fatalf("undo: %+v", p.Steps)
	}
	if after := snapshot(t, home); after != before {
		t.Errorf("left over:\n%s", after)
	}
}
