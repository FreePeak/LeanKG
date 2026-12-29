package core

import (
	"context"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/gitobj/gittest"
)

// A file changed after the index gives no certain row of a constant at a line
// that no longer holds it.
func TestConstantCallersAfterAnEdit(t *testing.T) {
	gittest.SkipWithoutGit(t)
	use := "import { NAMES } from './data'\nexport function has(n: string) { return NAMES.includes(n) }\n"
	for label, c := range map[string]struct{ now, want string }{
		"moved": {"import { NAMES } from './data'\n\n\nexport function has(n: string) { return NAMES.includes(n) }\n", "use.ts:4 "},
		"gone":  {"export function has(n: string) { return n }\n", ""},
	} {
		dir := t.TempDir()
		gittest.Git(t, dir, "init", "-q")
		gittest.WriteFile(t, dir, "data.ts", "export const NAMES = ['a', 'b']\n")
		gittest.WriteFile(t, dir, "use.ts", use)
		gittest.Git(t, dir, "add", ".")
		gittest.Git(t, dir, "commit", "-qm", "first")
		e := indexedEngine(t, dir)
		gittest.WriteFile(t, dir, "use.ts", c.now)
		ans, err := e.QueryAnswer(context.Background(), QueryRequest{Action: "callers", Query: "data.ts::NAMES", Format: FormatCompact})
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(ans.Text, "use.ts:2 ") || !strings.Contains(ans.Text, c.want) || !strings.Contains(ans.Text, "not verified") {
			t.Errorf("%s: want %q in\n%s", label, c.want, ans.Text)
		}
	}
}
