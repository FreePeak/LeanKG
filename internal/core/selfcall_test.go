package core

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A recursive call is no caller and counts in no total, but whoever changes the
// signature has to change it too, so the answer names it.
func TestCallersNameTheRecursion(t *testing.T) {
	dir := t.TempDir()
	for name, src := range map[string]string{
		"go.mod": "module demo\n\ngo 1.25\n",
		"a.go": `package demo

func Walk(n int) int {
	if n > 1 {
		return Walk(n-1) +
			Walk(n-2)
	}
	return n
}

func Start() int { return Walk(3) }

type Queue struct{ n int }

func (q *Queue) Drain() {
	if q.n > 0 {
		q.n--
		q.Drain()
	}
}

func Run(q *Queue) { q.Drain() }

func Plain() int { return 1 }

func Use() int { return Plain() }

type Wrap struct{ q *Queue }

func (w *Wrap) Drain() { w.q.Drain() }
`,
		"b.ts": `export function retry(n: number): number {
  return n ? retry(n - 1) : 0
}

export function go() {
  return retry(3)
}

export class Batch {
  flush(n: number) {
    if (n) this.flush(n - 1)
  }
}

export function drain(b: Batch) {
  b.flush(1)
}
`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	e := indexedEngine(t, dir)
	// A call of another value's method of the same name is no recursion the
	// index knows of.
	if out, err := e.Query(context.Background(), QueryRequest{Action: "callers", Query: "a.go::Wrap.Drain"}); err != nil || out["self_calls"] != nil {
		t.Errorf("Wrap.Drain: self_calls = %v (%v)", out["self_calls"], err)
	}
	for _, tc := range []struct{ symbol, state string }{
		{"a.go::Walk", ": 1, complete; also calls itself at line 5 (+1 more)"},
		{"a.go::Queue.Drain", ": 2, complete; also calls itself at line 18"},
		{"b.ts::retry", ": 1, complete; also calls itself at line 2"},
		{"b.ts::Batch.flush", ": 1, complete; also calls itself at line 11"},
		{"a.go::Plain", ": 1, complete"},
	} {
		text, _, err := e.Compact(context.Background(), QueryRequest{Action: "callers", Query: tc.symbol})
		if err != nil {
			t.Fatal(err)
		}
		t.Log(text)
		if !containsLine(text, tc.state) {
			t.Errorf("%s: %q lacks %q", tc.symbol, text, tc.state)
		}
		out, err := e.Query(context.Background(), QueryRequest{Action: "callers", Query: tc.symbol})
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := out["self_calls"]; ok != (tc.symbol != "a.go::Plain") {
			t.Errorf("%s: self_calls = %v", tc.symbol, out["self_calls"])
		}
	}
}

// containsLine says whether a line of text ends in state or continues it with
// the next word of the state line.
func containsLine(text, state string) bool {
	for _, line := range strings.Split(text, "\n") {
		if _, rest, ok := strings.Cut(line, state); ok && (rest == "" || rest[0] == ';') {
			return true
		}
	}
	return false
}
