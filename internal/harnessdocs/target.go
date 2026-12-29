package harnessdocs

import (
	"path/filepath"
	"strings"
)

// Target is the user-level path where harness reads the file of kind called
// name, and the config folder that path belongs to. It is the first user row of
// the sources table for that harness and kind, with the name put into the
// pattern; a skill's target is its folder. ok is false when the harness has no
// such place.
func Target(home, harness, kind, name string) (path, root string, ok bool) {
	dirs := baseDirs(home, "")
	for _, s := range sources {
		if s.harness != harness || s.kind != kind || s.base == baseProject {
			continue
		}
		// A home-relative row of another harness's base is a folder it only
		// reads; the shared harness has no base of its own.
		if s.base == baseHome && harness != HarnessShared {
			continue
		}
		segs := strings.Split(s.pattern, "/")
		if kind == KindSkill {
			segs = segs[:len(segs)-1] // SKILL.md
			if segs[len(segs)-1] == "**" {
				segs[len(segs)-1] = "*" // a new skill goes directly in the folder
			}
		}
		path, root = dirs[s.base], dirs[s.base]
		if s.base == baseHome {
			root = filepath.Join(root, segs[0])
		}
		for _, seg := range segs {
			if seg == "**" {
				continue
			}
			path = filepath.Join(path, strings.Replace(seg, "*", name, 1))
		}
		return path, root, true
	}
	return "", "", false
}

// Roots are the user-level config folders of the harnesses. ~/.claude is one
// even when CLAUDE_CONFIG_DIR names another profile: profiles link to it.
func Roots(home string) []string {
	dirs := baseDirs(home, "")
	return []string{
		dirs[baseClaude], filepath.Join(home, ".claude"), dirs[baseOpenCode], dirs[baseGemini],
		filepath.Join(home, ".agents"),
	}
}
