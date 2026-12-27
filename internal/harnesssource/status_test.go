package harnesssource

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fixture is a temp home with no harness files, a source repository and the
// options that use them.
func fixture(t *testing.T, manifest string) (home, src string, opts Options) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	src = repo(t, manifest)
	if src, err = filepath.EvalSymlinks(src); err != nil {
		t.Fatal(err)
	}
	return home, src, Options{Home: home, StateDir: filepath.Join(home, ".leankg", "harness-source"), Sources: []string{src}}
}

// snapshot is every path under root with its mode and content or link target.
func snapshot(t *testing.T, root string) string {
	t.Helper()
	var b strings.Builder
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		info, err := d.Info()
		if err != nil {
			return err
		}
		b.WriteString(rel + " " + info.Mode().String())
		switch {
		case d.Type()&fs.ModeSymlink != 0:
			dest, _ := os.Readlink(path)
			b.WriteString(" -> " + dest)
		case !d.IsDir():
			data, _ := os.ReadFile(path)
			b.WriteString(" " + string(data))
		}
		b.WriteString("\n")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func states(t *testing.T, opts Options) map[string]string {
	t.Helper()
	report, err := Status(opts)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, r := range report.Results {
		rel, _ := filepath.Rel(opts.Home, r.Target)
		if r.Target == "" {
			rel = r.Harness + " " + r.Kind + " " + r.Name
		}
		out[filepath.ToSlash(rel)] = r.State
	}
	return out
}

func link(t *testing.T, dest, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dest, path); err != nil {
		t.Fatal(err)
	}
}

func TestStatusReportsEachTargetAndWritesNothing(t *testing.T) {
	home, src, opts := fixture(t, fullManifest)
	// What a real machine holds: a real file where a link is expected, a link
	// made by the source's own installer, and broken links.
	write(t, home, map[string]string{".config/opencode/AGENTS.md": "old copy\n"})
	link(t, filepath.Join(src, "AGENTS.md"), filepath.Join(home, ".claude", "CLAUDE.md"))
	link(t, filepath.Join(home, "gone"), filepath.Join(home, ".claude", "rules", "db.md"))
	link(t, filepath.Join(home, "gone"), filepath.Join(home, ".agents", "skills", "old"))
	before := snapshot(t, home) + snapshot(t, src)

	got := states(t, opts)
	for target, want := range map[string]string{
		".claude/CLAUDE.md":           StateOK,
		".claude/rules/db.md":         StateBrokenLink,
		".claude/skills/rel":          StateMissing,
		".config/opencode/AGENTS.md":  StateForeign,
		".config/opencode/skills/rel": StateMissing,
		".gemini/GEMINI.md":           StateMissing,
		".gemini/config/rules/db.md":  StateMissing,
		".gemini/config/skills/rel":   StateMissing,
		".agents/skills/rel":          StateMissing,
		".agents/skills/old":          StateBrokenLink,
	} {
		if got[target] != want {
			t.Errorf("%s = %q, want %q (all: %v)", target, got[target], want, got)
		}
	}
	if len(got) != 10 {
		t.Errorf("results = %v", got)
	}
	if after := snapshot(t, home) + snapshot(t, src); after != before {
		t.Errorf("status wrote something:\n%s", after)
	}
}

func TestStatusRefusesAFolderThatLeadsOutAndNeverTargetsTheSource(t *testing.T) {
	home, src, opts := fixture(t, fullManifest)
	link(t, t.TempDir(), filepath.Join(home, ".claude", "rules"))
	link(t, filepath.Join(src, "rules"), filepath.Join(home, ".gemini", "config", "rules"))
	got := states(t, opts)
	if got[".claude/rules/db.md"] != StateRefused {
		t.Errorf("a folder linked outside = %q", got[".claude/rules/db.md"])
	}
	// The antigravity rule is rendered: writing it would write into the source.
	if got[".gemini/config/rules/db.md"] != StateRefused {
		t.Errorf("a folder linked into the source = %q", got[".gemini/config/rules/db.md"])
	}
}

func TestStatusUnsupportedAndSeveralSources(t *testing.T) {
	_, _, opts := fixture(t, "version: 1\nentries:\n  - {kind: command, from: rules/db.md, to: [antigravity]}\n  - {kind: rule, from: rules/db.md, to: [claude-code]}\n")
	team := opts.Sources[0]
	mine := repo(t, "version: 1\nentries:\n  - {kind: rule, from: rules/db.md, to: [claude-code]}\n")
	opts.Sources = []string{team, mine}
	report, err := Status(opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Results) != 2 || report.Results[1].Harness != "antigravity" || report.Results[1].State != StateUnsupported {
		t.Fatalf("results = %+v", report.Results)
	}
	if !strings.HasPrefix(report.Results[0].From[0], team) || !strings.Contains(strings.Join(report.Notes, "\n"), "rule db") {
		t.Errorf("without override the first source wins and it is reported: %+v %v", report.Results[0], report.Notes)
	}
	write(t, mine, map[string]string{ManifestName: "version: 1\nentries:\n  - {kind: rule, from: rules/db.md, to: [claude-code], override: true}\n"})
	report, err = Status(opts)
	if err != nil {
		t.Fatal(err)
	}
	if strings.HasPrefix(report.Results[0].From[0], team) {
		t.Errorf("override: true did not win: %+v", report.Results[0])
	}
}

// A harness folder linked to the source's own folder is in sync, also for an
// entry that is a link inside the repository (a vendored skill), and the broken
// links in that folder are still reported.
func TestStatusOfAFolderLinkedIntoTheSource(t *testing.T) {
	home, src, opts := fixture(t, "version: 1\nentries:\n  - {kind: skill, from: skills/vendored, to: [claude-code]}\n")
	write(t, src, map[string]string{"vendor/pack/SKILL.md": "x\n"})
	link(t, "../vendor/pack", filepath.Join(src, "skills", "vendored"))
	link(t, "../nowhere", filepath.Join(src, "skills", "dead"))
	link(t, filepath.Join(src, "skills"), filepath.Join(home, ".claude", "skills"))
	got := states(t, opts)
	if got[".claude/skills/vendored"] != StateOK || got[".claude/skills/dead"] != StateBrokenLink {
		t.Errorf("states = %v", got)
	}
}

func TestLoadRefusesAMarkdownLinkToAnotherKindOfFile(t *testing.T) {
	dir := repo(t, "version: 1\nentries:\n  - {kind: rule, from: rules/alias.md, to: [claude-code]}\n")
	link(t, "../auth.json", filepath.Join(dir, "rules", "alias.md"))
	if _, err := Load(dir); err == nil {
		t.Error("a .md link to a json file was accepted")
	}
}
