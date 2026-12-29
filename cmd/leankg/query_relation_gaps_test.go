package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// "complete" is a claim: an unresolved receiver with the target's name voids it.
func TestCompactCallersNeverCompleteWithUnresolvedSites(t *testing.T) {
	dir := t.TempDir()
	for name, src := range map[string]string{
		"go.mod": "module ex\n",
		"a/a.go": "package a\n\ntype Engine struct{}\n\nfunc (e *Engine) Answer() int { return 1 }\n\nfunc typed(e *Engine) { e.Answer() }\n\nfunc untyped(m []*Engine) {\n\tfor _, v := range wrap(m) {\n\t\tv.Answer()\n\t}\n}\n",
	} {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, stderr, code := runCLI(t, "index", dir, "--no-embed"); code != 0 {
		t.Fatalf("index exit %d: %s", code, stderr)
	}
	out, stderr, code := runCLI(t, "query", "a/a.go::Engine.Answer", "--action", "callers", "--compress", "--project", dir)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if strings.Contains(out, "complete") || !strings.Contains(out, "a/a.go:11") || !strings.Contains(out, "possible=1") {
		t.Fatalf("output = %q", out)
	}
	out, stderr, code = runCLI(t, "query", "a/a.go", "--kind", "impact", "--project", dir)
	if code != 0 || !strings.Contains(out, "a/a.go::typed") {
		t.Fatalf("file impact exit %d: %s %s", code, out, stderr)
	}
	_, stderr, code = runCLI(t, "query", "a/nope.go", "--kind", "impact", "--project", dir)
	if code != 0 || !strings.Contains(stderr, "not found: a/nope.go is not in the index") {
		t.Fatalf("unknown file exit %d: %s", code, stderr)
	}
}
