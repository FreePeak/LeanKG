package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// indexedRelationsProject indexes two same-named methods, a caller of each, and
// an interface with one implementer.
func indexedRelationsProject(t *testing.T) string {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("LEANKG_HOME", t.TempDir())
	dir := t.TempDir()
	files := map[string]string{
		"go.mod": "module ex\n\ngo 1.24\n",
		"a/a.go": `package a

type Engine struct{}

func (e *Engine) IndexDir() {}

type Sink interface {
	Put(v int)
	Flush()
}

type Mem struct{}

func (Mem) Put(v int) {}
func (Mem) Flush()    {}

func Drain(s Sink) { s.Put(1) }
`,
		"b/b.go": `package b

import "ex/a"

type Other struct{}

func (o *Other) IndexDir() {}

func useEngine(e *a.Engine) {
	e.IndexDir()
	e.IndexDir()
}

func useOther(o *Other) { o.IndexDir() }
`,
	}
	for rel, src := range files {
		p := filepath.Join(dir, rel)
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
	return dir
}

func TestQueryCompactRelations(t *testing.T) {
	dir := indexedRelationsProject(t)
	compact := func(seed, action string) (string, string, int) {
		return runCLI(t, "query", seed, "--action", action, "--compress", "--project", dir)
	}
	for _, tc := range []struct{ seed, action, want string }{
		{"Engine.IndexDir", "callers", "b/b.go:10,11 useEngine calls d1 | e.IndexDir()\n  :11 | e.IndexDir()\n" +
			"-- callers of a/a.go::Engine.IndexDir: 1, complete; index fresh; every indexed file naming it checked, tests included\n"},
		{"b.useEngine", "callees", "a/a.go:5 Engine.IndexDir calls d1 @10,11\n" +
			"-- callees of b/b.go::useEngine: 1, complete; index fresh\n"},
		{"Engine.IndexDir", "impact", "b/b.go:9 useEngine\n" +
			"-- impact of a/a.go::Engine.IndexDir: 1, complete; index fresh; every indexed file naming these checked, tests included\n"},
		{"Sink.Put", "callers", "a/a.go:14 Mem.Put implements d1 | func (Mem) Put(v int) {}\n" +
			"a/a.go:17 Drain calls d1 | func Drain(s Sink) { s.Put(1) }\n" +
			"-- callers of a/a.go::Sink.Put: 2, complete; index fresh; every indexed file naming it checked, tests included\n"},
		{"Mem.Put", "callers", "a/a.go:17 Drain calls d1 ?iface | func Drain(s Sink) { s.Put(1) }\n" +
			"-- callers of a/a.go::Mem.Put: 1, complete; 1 uncertain (?); index fresh; every indexed file naming it checked, tests included\n"},
	} {
		stdout, stderr, code := compact(tc.seed, tc.action)
		if code != 0 || stdout != tc.want {
			t.Errorf("%s %s: exit %d stderr %q\ngot:\n%swant:\n%s", tc.action, tc.seed, code, stderr, stdout, tc.want)
		}
	}

	// Two or three symbols of one name are all answered, one group each.
	stdout, _, code := compact("IndexDir", "callers")
	want := "2 symbols match IndexDir, each answered below:\n" +
		"b/b.go:10,11 useEngine calls d1 | e.IndexDir()\n  :11 | e.IndexDir()\n" +
		"-- callers of a/a.go::Engine.IndexDir: 1, complete; index fresh; every indexed file naming it checked, tests included\n" +
		"b/b.go:14 useOther calls d1 | func useOther(o *Other) { o.IndexDir() }\n" +
		"-- callers of b/b.go::Other.IndexDir: 1, complete; index fresh; every indexed file naming it checked, tests included\n"
	if code != 0 || stdout != want {
		t.Errorf("ambiguous: exit %d\ngot:\n%swant:\n%s", code, stdout, want)
	}

	stdout, stderr, code := compact("IndexDri", "callers")
	if code != 0 || stderr != "" || !strings.HasPrefix(stdout, "-- not found: IndexDri; did you mean ") || strings.Count(stdout, "\n") != 1 {
		t.Errorf("unknown: exit %d stdout %q stderr %q", code, stdout, stderr)
	}

	// Without the flag the JSON answer is what it was.
	stdout, _, code = runCLI(t, "query", "Engine.IndexDir", "--action", "callers", "--project", dir)
	var doc map[string]any
	if code != 0 || json.Unmarshal([]byte(stdout), &doc) != nil || doc["sites"] == nil {
		t.Errorf("json: exit %d\n%s", code, stdout)
	}
}
