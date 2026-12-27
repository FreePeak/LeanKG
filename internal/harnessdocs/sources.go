// Package harnessdocs indexes the instruction, rule, skill, agent and command
// files of the coding harnesses on this machine (Claude Code, opencode,
// Antigravity and the shared ~/.agents folder), so an agent in any of them can
// ask which one covers a subject and get the path to read.
//
// The sources table is an allow-list: only paths that match a row are opened,
// and nothing walks a whole config folder.
package harnessdocs

import (
	"os"
	"path/filepath"

	"github.com/FreePeak/LeanKG/internal/sessionlink/claudecode"
)

// Harness names.
const (
	HarnessClaude      = "claude-code"
	HarnessOpenCode    = "opencode"
	HarnessAntigravity = "antigravity"
	HarnessShared      = "shared"
)

// Kinds of a harness file.
const (
	KindInstruction = "instruction"
	KindRule        = "rule"
	KindSkill       = "skill"
	KindAgent       = "agent"
	KindCommand     = "command"
)

// Scopes.
const (
	ScopeUser    = "user"
	ScopeProject = "project"
)

// Harnesses and Kinds are the values the filters accept.
var (
	Harnesses = []string{HarnessClaude, HarnessOpenCode, HarnessAntigravity, HarnessShared}
	Kinds     = []string{KindInstruction, KindRule, KindSkill, KindAgent, KindCommand}
)

// The directory a pattern is relative to.
const (
	baseHome     = "home"
	baseClaude   = "claude"   // $CLAUDE_CONFIG_DIR, else ~/.claude
	baseOpenCode = "opencode" // $XDG_CONFIG_HOME/opencode, else ~/.config/opencode
	baseGemini   = "gemini"   // ~/.gemini
	baseProject  = "project"
)

// versionSegment is the pattern segment of a versioned skill package: only the
// highest semantic version of a package is indexed.
const versionSegment = "{version}"

// source is one allow-list row. pattern is slash-separated; "*" matches one
// name, "**" any number of directories.
type source struct {
	harness string
	base    string
	pattern string
	kind    string
}

func (s source) scope() string {
	if s.base == baseProject {
		return ScopeProject
	}
	return ScopeUser
}

// rows builds one source per pattern.
func rows(harness, base, kind string, patterns ...string) []source {
	out := make([]source, len(patterns))
	for i, p := range patterns {
		out[i] = source{harness: harness, base: base, pattern: p, kind: kind}
	}
	return out
}

// antigravitySkills are the flat and versioned skill layouts under dir.
func antigravitySkills(base, dir string) []source {
	return rows(HarnessAntigravity, base, KindSkill, dir+"/*/SKILL.md", dir+"/*/"+versionSegment+"/SKILL.md")
}

// sources is the allow-list. The first row that reaches a file names its kind.
// Each path is from the harness's documentation; docs/harness-index.md lists
// them.
var sources = func() []source {
	var t []source
	add := func(s []source) { t = append(t, s...) }

	// Claude Code.
	add(rows(HarnessClaude, baseClaude, KindInstruction, "CLAUDE.md"))
	add(rows(HarnessClaude, baseClaude, KindRule, "rules/**/*.md"))
	add(rows(HarnessClaude, baseClaude, KindSkill, "skills/*/SKILL.md"))
	add(rows(HarnessClaude, baseClaude, KindAgent, "agents/**/*.md"))
	add(rows(HarnessClaude, baseClaude, KindCommand, "commands/**/*.md"))
	add(rows(HarnessClaude, baseProject, KindInstruction, "CLAUDE.md", "CLAUDE.local.md", ".claude/CLAUDE.md"))
	add(rows(HarnessClaude, baseProject, KindRule, ".claude/rules/**/*.md"))
	add(rows(HarnessClaude, baseProject, KindSkill, ".claude/skills/*/SKILL.md"))
	add(rows(HarnessClaude, baseProject, KindAgent, ".claude/agents/**/*.md"))
	add(rows(HarnessClaude, baseProject, KindCommand, ".claude/commands/**/*.md"))

	// opencode, which also reads the Claude Code and ~/.agents skill folders.
	add(rows(HarnessOpenCode, baseOpenCode, KindInstruction, "AGENTS.md"))
	add(rows(HarnessOpenCode, baseOpenCode, KindSkill, "skills/**/SKILL.md", "skill/**/SKILL.md"))
	add(rows(HarnessOpenCode, baseOpenCode, KindAgent, "agents/**/*.md", "agent/**/*.md"))
	add(rows(HarnessOpenCode, baseOpenCode, KindCommand, "commands/**/*.md", "command/**/*.md"))
	add(rows(HarnessOpenCode, baseHome, KindSkill, ".claude/skills/*/SKILL.md", ".agents/skills/**/SKILL.md"))
	add(rows(HarnessOpenCode, baseProject, KindInstruction, "AGENTS.md"))
	add(rows(HarnessOpenCode, baseProject, KindSkill, ".opencode/skill/**/SKILL.md", ".opencode/skills/**/SKILL.md",
		".claude/skills/*/SKILL.md", ".agents/skills/**/SKILL.md"))
	add(rows(HarnessOpenCode, baseProject, KindAgent, ".opencode/agent/**/*.md", ".opencode/agents/**/*.md"))
	add(rows(HarnessOpenCode, baseProject, KindCommand, ".opencode/command/**/*.md", ".opencode/commands/**/*.md"))

	// Antigravity (the app and agy).
	add(rows(HarnessAntigravity, baseGemini, KindInstruction, "GEMINI.md", "AGENTS.md", "config/GEMINI.md", "config/AGENTS.md"))
	add(rows(HarnessAntigravity, baseGemini, KindRule, "config/rules/*.md"))
	add(antigravitySkills(baseGemini, "config/skills"))
	add(antigravitySkills(baseGemini, "skills"))
	add(antigravitySkills(baseGemini, "antigravity-cli/skills"))
	add(antigravitySkills(baseHome, ".agents/skills"))
	add(rows(HarnessAntigravity, baseGemini, KindAgent, "config/agents/*.md", "config/agents/*/agent.md"))
	add(rows(HarnessAntigravity, baseProject, KindInstruction, "GEMINI.md", "AGENTS.md", ".agents/GEMINI.md", ".agents/AGENTS.md"))
	add(rows(HarnessAntigravity, baseProject, KindRule, ".agents/rules/*.md"))
	add(antigravitySkills(baseProject, ".agents/skills"))
	add(rows(HarnessAntigravity, baseProject, KindAgent, ".agents/agents/*.md", ".agents/agents/*/agent.md"))

	// The shared folder itself.
	add(rows(HarnessShared, baseHome, KindSkill, ".agents/skills/**/SKILL.md"))
	return t
}()

// baseDirs resolves every base for one run. project is empty for a run without
// a project.
func baseDirs(home, project string) map[string]string {
	xdg := os.Getenv("XDG_CONFIG_HOME")
	if !filepath.IsAbs(xdg) {
		xdg = filepath.Join(home, ".config")
	}
	dirs := map[string]string{
		baseHome:     home,
		baseClaude:   claudecode.ConfigDir(home),
		baseOpenCode: filepath.Join(xdg, "opencode"),
		baseGemini:   filepath.Join(home, ".gemini"),
	}
	if project != "" {
		dirs[baseProject] = project
	}
	return dirs
}
