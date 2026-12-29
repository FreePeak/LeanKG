package core

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/FreePeak/LeanKG/internal/pathguard"
)

// A repository is not trusted, and what was indexed may since have been
// replaced: by a link that leads out of it, under a folder that is such a link,
// by a file that may not be read, or by a FIFO. An answer then prints nothing
// from outside, does not hang and is not complete.
func TestAnswersOverReplacedFiles(t *testing.T) {
	files := map[string]string{
		"go.mod":            "module demo\n\ngo 1.25\n",
		"t/t.go":            "package t\n\ntype Conf struct{}\n\ntype Other struct{}\n\nfunc Idle() {}\n",
		"r/r.go":            "package r\n\nfunc Walk(n int) {\n\tif n > 0 {\n\t\tWalk(n - 1)\n\t}\n}\n",
		"p/p.go":            "package p\n\ntype D struct{}\n\nfunc (D) Run() {}\n",
		"u/u.go":            "package u\n\nimport _ \"demo/p\"\n\nfunc Use(v interface{ Run() }) {\n\tv.Run()\n}\n",
		"x/x.go":            "package x\n\nfunc Z() {}\n",
		"k/k.go":            "package k\n\ntype Key struct{}\n",
		"i/i.go":            "package i\n\nimport \"demo/k\"\n\ntype Saver interface{ Save(k.Key) }\n",
		"impl/impl.go":      "package impl\n\nimport \"demo/k\"\n\ntype Disk struct{}\n\nfunc (Disk) Save(k.Key) {}\n",
		"vendor/lib/lib.go": "package lib\n\nimport \"demo/t\"\n\nvar _ = t.Other{}\n",
		"j/A.kt":            "fun ping() {}\n",
		"j/B.kt":            "fun z() {}\n",
		"ts/f.ts":           "export function go() {}\n",
		"ts/use.ts":         "export function use(x: any) {\n  x.go()\n}\n",
		"sh/base.ts":        "export class Base {}\n",
		"h/impl.ts":         "import { Base } from '../sh/base'\nexport class Impl extends Base {}\n",
	}
	cases := []struct {
		name, victim, action, query string
		// open says why the question is never complete, "" for one that is
		// until the file is replaced.
		open string
	}{
		{"a listed line", "u/u.go", "callers", "p/p.go::D.Run", "it has a possible site"},
		{"the recursion", "r/r.go", "callers", "r/r.go::Walk", ""},
		{"a type: the other files", "x/x.go", "callers", "t/t.go::Conf", ""},
		{"a type: its own file", "t/t.go", "callers", "t/t.go::Conf", ""},
		{"go.mod", "go.mod", "callers", "t/t.go::Conf", ""},
		{"vendored code", "vendor/lib/lib.go", "callers", "t/t.go::Idle", ""},
		{"a name alone", "j/B.kt", "callers", "j/A.kt::ping", "no receiver is typed in Kotlin"},
		{"a script", "ts/use.ts", "callers", "ts/f.ts::go", "it has a possible site"},
		{"an heir", "h/impl.ts", "implementers", "sh/base.ts::Base", ""},
		{"an implementer", "impl/impl.go", "implementers", "i/i.go::Saver", ""},
	}
	write := func(t *testing.T, path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	marked := func(name string) string {
		if name == "go.mod" {
			return "module OUTSIDE\n"
		}
		return strings.ReplaceAll(files[name], "\n", " // OUTSIDE\n")
	}
	must := func(t *testing.T, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	replaced := map[string]func(t *testing.T, dir, victim string){
		"link out": func(t *testing.T, dir, victim string) {
			to := filepath.Join(t.TempDir(), "f")
			write(t, to, marked(victim))
			must(t, os.Remove(filepath.Join(dir, victim)))
			must(t, os.Symlink(to, filepath.Join(dir, victim)))
		},
		"folder link out": func(t *testing.T, dir, victim string) {
			out := t.TempDir()
			write(t, filepath.Join(out, filepath.Base(victim)), marked(victim))
			folder := filepath.Join(dir, filepath.Dir(victim))
			must(t, os.RemoveAll(folder))
			must(t, os.Symlink(out, folder))
		},
		"no permission": func(t *testing.T, dir, victim string) {
			if os.Geteuid() == 0 {
				t.Skip("root reads all")
			}
			must(t, os.Chmod(filepath.Join(dir, victim), 0))
		},
		"fifo": func(t *testing.T, dir, victim string) {
			must(t, os.Remove(filepath.Join(dir, victim)))
			must(t, syscall.Mkfifo(filepath.Join(dir, victim), 0o644))
		},
	}
	for _, c := range cases {
		for how, replace := range replaced {
			if c.victim == "go.mod" && how == "folder link out" {
				continue
			}
			t.Run(c.name+"/"+how, func(t *testing.T) {
				dir := t.TempDir()
				for name, text := range files {
					write(t, filepath.Join(dir, name), text)
				}
				e := indexedEngine(t, dir)
				before := compactAnswer(t, e, c.action, c.query)
				if c.open == "" && !completeState(before) {
					t.Fatalf("not complete before the file is replaced:\n%s", before)
				}
				replace(t, dir, c.victim)
				ans, err := e.QueryAnswer(context.Background(), QueryRequest{Action: c.action, Query: c.query, Format: FormatCompact})
				if err != nil {
					t.Fatal(err)
				}
				// go.mod gives import paths: without it they are not known, and
				// no file is named.
				named := c.victim == "go.mod" || strings.Contains(ans.Text, "not read: ")
				if strings.Contains(ans.Text, "OUTSIDE") || !strings.Contains(ans.Text, stateUnverified) || !named {
					t.Errorf("before:\n%s\nafter:\n%s", before, ans.Text)
				}
			})
		}
	}
}

// What the other readers of the work tree do with a file they may not take.
func TestReadersRefuseALinkOut(t *testing.T) {
	dir, out := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(out, "a.ts"), []byte("export class Widget {} // OUTSIDE\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a.ts"), []byte("export class Widget {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	e := indexedEngine(t, dir)
	if err := os.Remove(filepath.Join(dir, "a.ts")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(out, "a.ts"), filepath.Join(dir, "a.ts")); err != nil {
		t.Fatal(err)
	}
	if at, err := e.declarations(context.Background(), "Widget", "", "", false); err != nil || at != "" {
		t.Errorf("declarations = %q, %v", at, err)
	}
	lines, unread := namedLines(dir, []string{"a.ts", "gone.ts"}, "Widget")
	if len(lines) != 0 || len(unread) != 1 || unread["a.ts"] == nil {
		t.Errorf("namedLines = %v, unread %v", lines, unread)
	}
}

// completeState reports that the state line of a compact answer says complete.
func completeState(text string) bool {
	for line := range strings.Lines(text) {
		if strings.HasPrefix(line, "-- ") {
			return strings.Contains(line, " "+stateComplete) && !strings.Contains(line, stateUnverified)
		}
	}
	return false
}

// A file left out for its size is searched for the name, or said not to be.
func TestALeftOutFileThatCannotBeRead(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads all")
	}
	dir := t.TempDir()
	for name, text := range map[string]string{
		"base.ts": "export class Base {}\n",
		"big.ts":  strings.Repeat("// x\n", 300_000),
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	e := indexedEngine(t, dir)
	if before := compactAnswer(t, e, "implementers", "base.ts::Base"); !completeState(before) {
		t.Fatalf("not complete before:\n%s", before)
	}
	if err := os.Chmod(filepath.Join(dir, "big.ts"), 0); err != nil {
		t.Fatal(err)
	}
	if after := compactAnswer(t, e, "implementers", "base.ts::Base"); completeState(after) || !strings.Contains(after, "not read: big.ts, no permission") {
		t.Errorf("after:\n%s", after)
	}
}

// The lines of one answer are read one file after the other: a folder that is
// replaced by a link between two of them is refused.
func TestAFolderReplacedInTheMiddleOfAnAnswer(t *testing.T) {
	dir, out := t.TempDir(), t.TempDir()
	for _, path := range []string{filepath.Join(dir, "a", "one.go"), filepath.Join(dir, "a", "two.go"), filepath.Join(out, "two.go")} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("package a\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	text := (&Engine{projectDir: dir}).sourceLines()
	if line, err := text("a/one.go", 1); err != nil || line != "package a" {
		t.Fatalf("before: %q, %v", line, err)
	}
	if err := os.RemoveAll(filepath.Join(dir, "a")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(out, filepath.Join(dir, "a")); err != nil {
		t.Fatal(err)
	}
	if line, err := text("a/two.go", 1); line != "" || !errors.Is(err, pathguard.ErrLink) {
		t.Errorf("after: %q, %v", line, err)
	}
}
