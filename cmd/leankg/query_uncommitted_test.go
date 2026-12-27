package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A callers or impact answer reflects the uncommitted files for the asked name,
// and says nothing about them when they do not hold it.
func TestCallersReadTheUncommittedFilesForTheName(t *testing.T) {
	dir := writeFiles(t, map[string]string{
		"go.mod":  "module ex\n",
		"a/a.go":  "package a\n\nfunc Target() {}\n\nfunc Keep() { Target() }\n",
		"a/b.go":  "package a\n\nfunc Gone() { Target() }\n",
		"a/c.go":  "package a\n\nfunc Lonely() {}\n",
		"a/d.go":  "package a\n\nfunc Other() {}\n",
		"a/m.go":  "package a\n\nfunc Moved() {\n\tTarget()\n}\n",
		".ignore": "\n",
	})
	for _, args := range [][]string{{"init", "-q"}, {"add", "-A"}, {"commit", "-qm", "c"}} {
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "core.hooksPath=/dev/null"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	if _, stderr, code := runCLI(t, "index", dir, "--no-embed"); code != 0 {
		t.Fatalf("index exit %d: %s", code, stderr)
	}
	for name, src := range map[string]string{
		"a/b.go": "package a\n\nfunc Gone() {}\n",
		"a/m.go": "package a\n\n// two\n// lines\nfunc Moved() {\n\tTarget()\n}\n",
		"a/d.go": "package a\n\n// Target in a comment is no use.\nfunc Other() {}\n",
		"a/e.go": "package a\n\nfunc Added() {\n\tTarget()\n\tFresh()\n}\n\nfunc Fresh() {}\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, action := range []string{"callers", "impact"} {
		out := queryOK(t, dir, "a/a.go::Target", "--action", action, "--compress")
		for _, want := range []string{"uncommitted: a/e.go:4 | Target()\n", "(1 dropped:", "1 uncommitted lines not resolved", "; uncommitted changes"} {
			if !strings.Contains(out, want) {
				t.Fatalf("%s = %q, want %q", action, out, want)
			}
		}
		// A line that only moved stays a row, at its new number.
		moved := "a/m.go:6 Moved calls"
		if action == "impact" {
			moved = "a/m.go:3 Moved calls" // impact names the declaration the index holds
		}
		if !strings.Contains(out, moved) || strings.Contains(out, "uncommitted: a/m.go") {
			t.Fatalf("%s moved row = %q", action, out)
		}
		if strings.Contains(out, "Gone") || strings.Contains(out, "a/a.go:3 |") || strings.Contains(out, "d.go") {
			t.Fatalf("%s keeps a stale row or lists a comment or the declaration: %q", action, out)
		}
		out = queryOK(t, dir, "a/c.go::Lonely", "--action", action, "--compress")
		if strings.Contains(out, "uncommitted") || !strings.Contains(out, ", complete; index fresh") {
			t.Fatalf("%s of a name no changed file holds = %q", action, out)
		}
		// A symbol only a changed file declares is answered from there.
		out = queryOK(t, dir, "Fresh", "--action", action, "--compress")
		if !strings.Contains(out, "uncommitted: a/e.go:5 | Fresh()\n") || !strings.Contains(out, "only in uncommitted files") {
			t.Fatalf("%s of an added symbol = %q", action, out)
		}
		out = queryOK(t, dir, "a/a.go::Target", "--action", action)
		if action == "callers" && !strings.Contains(out, "a/m.go:6 a/m.go::Moved | Target()") && !strings.Contains(out, "a/m.go:6") {
			t.Fatalf("envelope keeps the old line: %s", out)
		}
		for _, want := range []string{`"uncommitted"`, `"stale_dropped": 1`, `"freshness": "possibly_stale"`} {
			if !strings.Contains(out, want) {
				t.Fatalf("%s envelope = %s, want %s", action, out, want)
			}
		}
		out = queryOK(t, dir, "a/c.go::Lonely", "--action", action)
		if strings.Contains(out, "uncommitted") || strings.Contains(out, "worktree") || strings.Contains(out, "possibly_stale") {
			t.Fatalf("%s envelope of an untouched name = %s", action, out)
		}
		if out = queryOK(t, dir, "Fresh", "--action", action); !strings.Contains(out, "a/e.go:5 | Fresh()") {
			t.Fatalf("%s envelope of an added symbol = %s", action, out)
		}
	}
}
