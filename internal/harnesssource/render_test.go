package harnesssource

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func read(t *testing.T, path ...string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(path...))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestRenderAntigravityRuleAndOpenCodeCombinedInstruction(t *testing.T) {
	home, src, opts := fixture(t, `version: 1
entries:
  - {kind: instruction, from: AGENTS.md, to: [opencode]}
  - {kind: rule, from: rules/db.md, to: [antigravity, opencode]}
  - {kind: rule, from: rules/go.md, to: [antigravity, opencode]}
`)
	write(t, src, map[string]string{"rules/go.md": "---\npaths: [\"*.go\"]\n---\nrun gofmt\n"})
	apply(t, opts)
	inSync(t, opts)

	plain := read(t, home, ".gemini", "config", "rules", "db.md")
	if !strings.HasPrefix(plain, "---\n# leankg-harness: source=rules/db.md sha256=") || !strings.Contains(plain, "\ntrigger: always_on\n---\nmigrations take two steps\n") {
		t.Errorf("rendered rule:\n%s", plain)
	}
	scoped := read(t, home, ".gemini", "config", "rules", "go.md")
	if !strings.Contains(scoped, "trigger: always_on\n") || !strings.Contains(scoped, "paths: [\"*.go\"]\n---\nrun gofmt\n") {
		t.Errorf("rendered rule with frontmatter:\n%s", scoped)
	}
	combined := read(t, home, ".config", "opencode", "AGENTS.md")
	_, body, _ := strings.Cut(combined, "\n")
	if !strings.HasPrefix(combined, "<!-- leankg-harness: source=AGENTS.md, rules/db.md, rules/go.md sha256=") ||
		body != "# rules for all\n\nmigrations take two steps\n\nrun gofmt\n" {
		t.Errorf("combined instruction:\n%s", combined)
	}
	write(t, src, map[string]string{"rules/db.md": "three steps\n"})
	got := states(t, opts)
	if got[".config/opencode/AGENTS.md"] != StateStale || got[".gemini/config/rules/db.md"] != StateStale || got[".gemini/config/rules/go.md"] != StateOK {
		t.Errorf("after a rule edit = %v", got)
	}
}

// With no instruction entry the combined file holds rules only, without their
// frontmatter.
func TestRenderCombinedWithoutAnInstruction(t *testing.T) {
	home, src, opts := fixture(t, "version: 1\nentries:\n  - {kind: rule, from: rules/go.md, to: [opencode]}\n")
	write(t, src, map[string]string{"rules/go.md": "---\ntrigger: glob\n---\nrun gofmt\n"})
	apply(t, opts)
	_, body, _ := strings.Cut(read(t, home, ".config", "opencode", "AGENTS.md"), "\n")
	if body != "run gofmt\n" {
		t.Errorf("body = %q", body)
	}
}
