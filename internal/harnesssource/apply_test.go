package harnesssource

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func apply(t *testing.T, opts Options, adopt ...string) Plan {
	t.Helper()
	p, err := Apply(opts, adopt)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func inSync(t *testing.T, opts Options) {
	t.Helper()
	report, err := Status(opts)
	if err != nil {
		t.Fatal(err)
	}
	if report.ExitCode() != 0 {
		t.Fatalf("not in sync: %v", states(t, opts))
	}
}

const copyManifest = `version: 1
entries:
  - {kind: instruction, from: AGENTS.md, to: [opencode], mode: copy}
  - {kind: rule, from: rules/db.md, to: [claude-code]}
  - {kind: skill, from: skills/rel, to: [claude-code, shared]}
`

func TestApplyCreatesUpdatesAndLeavesEditsAlone(t *testing.T) {
	home, src, opts := fixture(t, copyManifest)
	if p := apply(t, opts); p.ExitCode() != 0 || len(p.Steps) != 4 {
		t.Fatalf("apply: %+v", p.Steps)
	}
	inSync(t, opts)
	if dest, err := os.Readlink(filepath.Join(home, ".claude", "rules", "db.md")); err != nil || dest != filepath.Join(src, "rules", "db.md") {
		t.Errorf("rule link = %q, %v", dest, err)
	}
	copied := filepath.Join(home, ".config", "opencode", "AGENTS.md")
	data, _ := os.ReadFile(copied)
	if !strings.HasPrefix(string(data), "<!-- leankg-harness: source=AGENTS.md sha256=") {
		t.Errorf("copy has no marker: %s", data)
	}
	// A second apply changes nothing and keeps no new journal.
	before := snapshot(t, home)
	if p := apply(t, opts); len(p.Steps) != 0 || snapshot(t, home) != before {
		t.Errorf("second apply: %+v", p.Steps)
	}

	write(t, src, map[string]string{"AGENTS.md": "# changed\n"})
	if got := states(t, opts)[".config/opencode/AGENTS.md"]; got != StateStale {
		t.Errorf("after a source edit = %q", got)
	}
	apply(t, opts)
	inSync(t, opts)

	write(t, home, map[string]string{".config/opencode/AGENTS.md": "hand edit\n"})
	if got := states(t, opts)[".config/opencode/AGENTS.md"]; got != StateEdited {
		t.Errorf("after a hand edit = %q", got)
	}
	if p := apply(t, opts); p.ExitCode() != 1 {
		t.Errorf("apply over an edit: %+v", p.Steps)
	}
	if data, _ := os.ReadFile(copied); string(data) != "hand edit\n" {
		t.Errorf("an edited file was overwritten: %s", data)
	}
}

// Without the records a written file is still told from a foreign or an edited
// one by its marker.
func TestMarkerStandsInForALostRecord(t *testing.T) {
	home, src, opts := fixture(t, copyManifest)
	apply(t, opts)
	if err := os.RemoveAll(opts.StateDir); err != nil {
		t.Fatal(err)
	}
	inSync(t, opts)
	write(t, src, map[string]string{"AGENTS.md": "# changed\n"})
	if got := states(t, opts)[".config/opencode/AGENTS.md"]; got != StateStale {
		t.Errorf("stale without records = %q", got)
	}
	path := filepath.Join(home, ".config", "opencode", "AGENTS.md")
	data, _ := os.ReadFile(path)
	write(t, home, map[string]string{".config/opencode/AGENTS.md": string(data) + "more\n"})
	if got := states(t, opts)[".config/opencode/AGENTS.md"]; got != StateEdited {
		t.Errorf("edited without records = %q", got)
	}
}

func TestApplyContinuesPastAFailureAndASecondRunRepairs(t *testing.T) {
	home, _, opts := fixture(t, copyManifest)
	// A file where a folder is needed makes one harness fail.
	write(t, home, map[string]string{".config": "not a folder"})
	p := apply(t, opts)
	if p.ExitCode() != 2 {
		t.Fatalf("exit %d: %+v", p.ExitCode(), p.Steps)
	}
	if _, err := os.Lstat(filepath.Join(home, ".agents", "skills", "rel")); err != nil {
		t.Errorf("one failing harness stopped the others: %v", err)
	}
	if err := os.Remove(filepath.Join(home, ".config")); err != nil {
		t.Fatal(err)
	}
	apply(t, opts)
	inSync(t, opts)
}
