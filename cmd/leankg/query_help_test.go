package main

import (
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/core"
)

// Every command in the question table of `query -h` runs as it is printed, with
// a symbol in place of each letter.
func TestQueryHelpCommandsRun(t *testing.T) {
	_, help, code := runCLI(t, "query", "-h")
	if code != 0 || !strings.Contains(help, core.ReadRule) || !strings.Contains(help, core.GlobRule) || !strings.Contains(help, core.BehaviourRule) {
		t.Fatalf("query -h exit %d:\n%s", code, help)
	}
	if !strings.Contains(help, "leankg query X --action callers --depth 2 --compress") {
		t.Errorf("no command for two levels of callers:\n%s", help)
	}
	dir := answerFixture(t)
	if _, stderr, code := runCLI(t, "index", dir, "--no-embed"); code != 0 {
		t.Fatalf("index exit %d: %s", code, stderr)
	}
	symbols := map[string]string{"X": "cart.round", "A": "cart.checkout", "B": "cart.round", `"words"`: "round"}
	ran := 0
	for line := range strings.SplitSeq(help, "\n") {
		_, command, ok := strings.Cut(line, "leankg query ")
		if !ok {
			continue
		}
		args := []string{"query"}
		for _, word := range strings.Fields(command) {
			if symbol, ok := symbols[word]; ok {
				word = symbol
			}
			args = append(args, word)
		}
		out, stderr, code := runCLI(t, append(args, "--project", dir)...)
		if code != 0 || !strings.Contains(out, "cart/cart.go") || strings.Contains(out, "not found") {
			t.Errorf("%v: exit %d %s%s", args, code, out, stderr)
		}
		ran++
	}
	if ran != len(core.Questions) {
		t.Errorf("ran %d commands of %d:\n%s", ran, len(core.Questions), help)
	}
}
