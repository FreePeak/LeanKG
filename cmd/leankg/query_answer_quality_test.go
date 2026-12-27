package main

import (
	"os"
	"path/filepath"
	"testing"
)

// writeFiles writes files (repo-relative path -> content) under a fresh dir.
func writeFiles(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for rel, body := range files {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// answerFixture is a small module; every test of the answer shapes reads it.
func answerFixture(t *testing.T) string {
	t.Helper()
	dir := writeFiles(t, map[string]string{
		"go.mod": "module ex\n",
		"cart/cart.go": "package cart\n\n// Total adds the prices of the basket.\nfunc Total(prices []int) int {\n" +
			"\tsum := 0\n\tfor _, p := range prices {\n\t\tsum += round(p)\n\t}\n\treturn sum\n}\n\n" +
			"func round(p int) int { return p }\n",
	})
	if _, stderr, code := runCLI(t, "index", dir, "--no-embed"); code != 0 {
		t.Fatalf("index exit %d: %s", code, stderr)
	}
	return dir
}

// queryOK runs query on dir and returns stdout.
func queryOK(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, stderr, code := runCLI(t, append(append([]string{"query"}, args...), "--project", dir)...)
	if code != 0 {
		t.Fatalf("query %v exit %d: %s", args, code, stderr)
	}
	return out
}

func TestCompactSearchPrintsOneLinePerHit(t *testing.T) {
	dir := answerFixture(t)
	const want = "cart/cart.go:4 Total | func Total(prices []int) int {\n"
	for _, args := range [][]string{
		{"basket prices", "--action", "search", "--compress"},
		{"Total", "--action", "exact", "--compress"},
		{"Total", "--compress"},
	} {
		if got := queryOK(t, dir, args...); got != want {
			t.Fatalf("query %v = %q, want %q", args, got, want)
		}
	}
}
