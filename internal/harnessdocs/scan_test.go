package harnessdocs

import (
	"os"
	"slices"
	"strings"
	"testing"
)

func TestDiscoveryPerHarness(t *testing.T) {
	f := newFixture(t)
	for rel, body := range map[string]string{
		// Claude Code, user level.
		".claude/CLAUDE.md":              "cc user instructions",
		".claude/rules/go/style.md":      "cc nested rule",
		".claude/skills/deploy/SKILL.md": "cc deploy skill",
		".claude/agents/review/sec.md":   "cc security agent",
		".claude/commands/ship.md":       "cc ship command",
		".claude/skills/a/b/SKILL.md":    "too deep for claude",
		".claude/skills/deploy/extra.md": "not a skill file",
		// opencode, user level.
		".config/opencode/AGENTS.md":                   "oc instructions",
		".config/opencode/skill/one/SKILL.md":          "oc singular skill",
		".config/opencode/skills/team/two/SKILL.md":    "oc grouped skill",
		".config/opencode/skills/team/two/in/SKILL.md": "inside a skill folder",
		".config/opencode/agent/oca.md":                "oc agent",
		".config/opencode/commands/team/occ.md":        "oc command",
		// Antigravity.
		".gemini/GEMINI.md":                                "ag instructions",
		".gemini/config/rules/ts.md":                       "ag rule",
		".gemini/config/rules/deep/no.md":                  "ag nested rule is not loaded",
		".gemini/config/skills/pkg/1.2.0/SKILL.md":         "ag old version",
		".gemini/config/skills/pkg/v1.10.0/SKILL.md":       "ag new version",
		".gemini/config/agents/helper.md":                  "ag agent",
		".gemini/config/agents/boxed/agent.md":             "ag boxed agent",
		".gemini/skills/shared-gem/SKILL.md":               "ag shared skill",
		".gemini/antigravity-cli/skills/cli-only/SKILL.md": "ag cli skill",
		// Shared.
		".agents/skills/common/SKILL.md": "shared skill",
		// Project.
		"work/proj/CLAUDE.md":                      "project claude",
		"work/proj/CLAUDE.local.md":                "project local",
		"work/proj/AGENTS.md":                      "project agents",
		"work/proj/GEMINI.md":                      "project gemini",
		"work/proj/.claude/rules/db.md":            "project rule",
		"work/proj/.claude/skills/pskill/SKILL.md": "project cc skill",
		"work/proj/.opencode/command/pcmd.md":      "project oc command",
		"work/proj/.agents/rules/agr.md":           "project ag rule",
		"work/proj/.agents/skills/ags/SKILL.md":    "project ag skill",
		"work/proj/.agents/agents/aga.md":          "project ag agent",
		"work/proj/docs/CLAUDE.md":                 "nested project file",
	} {
		f.write(rel, body+"\n")
	}
	res := f.sync(f.project)
	got := keys(f.list(f.project))
	want := []string{
		"project agent aga antigravity",
		"project command pcmd opencode",
		"project instruction AGENTS antigravity,opencode",
		"project instruction CLAUDE claude-code",
		"project instruction CLAUDE.local claude-code",
		"project instruction GEMINI antigravity",
		"project rule agr antigravity",
		"project rule db claude-code",
		"project skill ags antigravity,opencode",
		"project skill pskill claude-code,opencode",
		"user agent boxed antigravity",
		"user agent helper antigravity",
		"user agent oca opencode",
		"user agent review/sec claude-code",
		"user command ship claude-code",
		"user command team/occ opencode",
		"user instruction AGENTS opencode",
		"user instruction CLAUDE claude-code",
		"user instruction GEMINI antigravity",
		"user rule go/style claude-code",
		"user rule ts antigravity",
		"user skill cli-only antigravity",
		"user skill common antigravity,opencode,shared",
		"user skill deploy claude-code,opencode",
		"user skill one opencode",
		"user skill pkg antigravity",
		"user skill shared-gem antigravity",
		"user skill two opencode",
	}
	if !slices.Equal(got, want) {
		t.Errorf("rows:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if res.Documents != len(want) {
		t.Errorf("Documents = %d, want %d", res.Documents, len(want))
	}
	for _, r := range f.list(f.project) {
		if !strings.HasPrefix(r.Path, "~/") {
			t.Errorf("path %q does not start with ~/", r.Path)
		}
		if r.Name == "pkg" && !strings.Contains(r.Excerpt, "ag new version") {
			t.Errorf("pkg excerpt = %q, want the highest version", r.Excerpt)
		}
	}
}

func TestOnlyAllowListedFilesAreOpened(t *testing.T) {
	f := newFixture(t)
	const marker = "zzsecretmarker"
	for _, rel := range []string{
		".claude/settings.json", ".claude/auth.json", ".claude/history.jsonl", ".claude/.credentials.json",
		".claude/projects/p/memory/note.md", ".claude/rules/state.db", ".claude/skills/s/notes.md",
		".claude/plugins/installed_plugins.json", ".config/opencode/opencode.json", ".config/opencode/auth.json",
		".gemini/settings.json", ".gemini/oauth_creds.json", ".gemini/antigravity-cli/brain/x.md",
		".gemini/antigravity-cli/conversations/c.db", ".gemini/antigravity-cli/builtin/skills/b/SKILL.md",
		".gemini/config/mcp_config.json", "work/proj/.claude/settings.local.json", "work/proj/.mcp.json",
	} {
		f.write(rel, marker+"\n")
	}
	f.write(".claude/rules/ok.md", "allowed rule\n")
	// Links that leave the allow-list: a settings file, a file outside the home,
	// a directory that is the whole home, and a project file pointing out of it.
	f.link(f.path(".claude/settings.json"), ".claude/rules/settings.md")
	outside := t.TempDir() + "/outside.md"
	if err := os.WriteFile(outside, []byte(marker), 0o644); err != nil {
		t.Fatal(err)
	}
	f.link(outside, ".claude/rules/outside.md")
	f.link(f.home, ".claude/agents/everything")
	f.link(f.path(".claude"), ".claude/commands/config")
	f.write("elsewhere/home-only.md", marker+"\n")
	f.link(f.path("elsewhere/home-only.md"), "work/proj/.claude/rules/escape.md")

	var opened []string
	old := readFile
	readFile = func(p string) ([]byte, error) {
		opened = append(opened, p)
		return old(p)
	}
	t.Cleanup(func() { readFile = old })

	f.sync(f.project)
	if want := []string{f.path(".claude/rules/ok.md")}; !slices.Equal(opened, want) {
		t.Errorf("opened %v, want %v", opened, want)
	}
	if got := names(f.list(f.project)); !slices.Equal(got, []string{"ok"}) {
		t.Errorf("rows = %v, want [ok]", got)
	}
	if got := f.search(f.project, marker); len(got) != 0 {
		t.Errorf("forbidden content indexed: %v", keys(got))
	}
}

func TestSymlinkedProfilesCollapseToOneRow(t *testing.T) {
	f := newFixture(t)
	f.write("shared/skills/release/SKILL.md", skillFile("release", "Cut a release.", "steps"))
	f.link(f.path("shared/skills/release"), ".claude-work/skills/release")
	f.link(f.path("shared/skills/release"), ".claude/skills/release")
	f.link(f.path("shared/skills/release"), ".agents/skills/release")
	f.write("shared/rules/common.md", "common rule\n")
	f.link(f.path("shared/rules"), ".claude-work/rules")
	f.link(f.path("shared/rules/common.md"), ".gemini/config/rules/common.md")
	t.Setenv("CLAUDE_CONFIG_DIR", f.path(".claude-work"))

	res := f.sync("")
	got := f.list("")
	want := []string{
		"user rule common antigravity,claude-code",
		"user skill release antigravity,claude-code,opencode,shared",
	}
	if !slices.Equal(keys(got), want) {
		t.Fatalf("rows = %q, want %q", keys(got), want)
	}
	if res.Paths <= res.Documents {
		t.Errorf("Paths = %d, Documents = %d: want several paths per row", res.Paths, res.Documents)
	}
	for _, r := range got {
		if len(r.Paths) < 2 {
			t.Errorf("%s: paths = %v, want every path that sees it", r.Name, r.Paths)
		}
	}
}

func TestCopiesWithSameNameKindAndContentMerge(t *testing.T) {
	f := newFixture(t)
	body := skillFile("tdd", "Test first.", "red then green")
	f.write(".claude/skills/tdd/SKILL.md", body)
	f.write(".gemini/skills/tdd/SKILL.md", body)
	f.write(".config/opencode/skills/tdd/SKILL.md", skillFile("tdd", "Test first.", "another text"))
	f.sync("")
	want := []string{
		"user skill tdd antigravity,claude-code,opencode",
		"user skill tdd opencode",
	}
	if got := keys(f.list("")); !slices.Equal(got, want) {
		t.Errorf("rows = %q, want %q", got, want)
	}
}

func TestMultilineDescriptionAndPathFields(t *testing.T) {
	f := newFixture(t)
	f.write(".claude/skills/pdf/SKILL.md", "---\nname: pdf\ndescription: >\n  Extract text from\n  portable documents.\npaths:\n  - \"docs/**/*.pdf\"\n  - reports\n---\nbody\n")
	f.write(".gemini/config/rules/ts.md", "---\ntrigger: glob\nglobs: *.ts, *.tsx\ndescription: Typed code\n---\nbody\n")
	f.sync("")
	got := map[string]Result{}
	for _, r := range f.list("") {
		got[r.Name] = r
	}
	if want := "Extract text from portable documents."; got["pdf"].Description != want {
		t.Errorf("description = %q, want %q", got["pdf"].Description, want)
	}
	if len(f.search("", "reports")) != 1 {
		t.Error("a paths entry is not searchable")
	}
	// Unquoted globs are invalid YAML: the line-based reader still answers.
	if got["ts"].Description != "Typed code" {
		t.Errorf("fallback description = %q", got["ts"].Description)
	}
}

func TestExcerptIsCappedAndClean(t *testing.T) {
	f := newFixture(t)
	f.write(".claude/rules/long.md", "---\ndescription: bad\x1b[31m\u202ename\n---\nhead\x00\x07 "+strings.Repeat("word ", 500)+"tailtoken\n")
	f.sync("")
	got := f.search("", "tailtoken")
	if len(got) != 1 {
		t.Fatalf("results = %v", keys(got))
	}
	r := got[0]
	if n := len([]rune(r.Excerpt)); n == 0 || n > 300 {
		t.Errorf("excerpt has %d runes, want 1..300", n)
	}
	for _, s := range []string{r.Excerpt, r.Description, r.Name, r.Path} {
		if strings.ContainsAny(s, "\x00\x07\x1b\u202e\n") {
			t.Errorf("control characters left in %q", s)
		}
	}
}
