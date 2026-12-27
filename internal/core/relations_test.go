package core

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// relationsProject is two types with a method of the same name, one caller of
// each, and an interface whose second implementer no caller dispatches to.
func relationsProject(t *testing.T) *Engine {
	t.Helper()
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

type Disk struct{}

func (Disk) Put(v int) {}
func (Disk) Flush()    {}

type Half struct{}

func (Half) Put(v int) {}

func Drain(s Sink) { s.Put(1) }
`,
		"b/b.go": `package b

import "ex/a"

type Other struct{}

func (o *Other) IndexDir() {}

func useEngine(e *a.Engine) { e.IndexDir() }

func useOther(o *Other) { o.IndexDir() }

func direct(m a.Mem) { m.Put(2) }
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
	e := engineAt(t, dir)
	if _, err := e.Import(context.Background(), ImportRequest{Action: "repo", Path: "."}); err != nil {
		t.Fatal(err)
	}
	return e
}

func callerAnswer(t *testing.T, e *Engine, seed string) map[string]any {
	t.Helper()
	out, err := e.Query(context.Background(), QueryRequest{Action: "callers", Query: seed})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// A Type.Method seed names one receiver, so a same-named method of another type
// keeps its callers out; a bare name that merges both says so.
func TestCallersResolveByReceiver(t *testing.T) {
	e := relationsProject(t)
	got := callerAnswer(t, e, "Engine.IndexDir")["callers"].([]string)
	if !slices.Equal(got, []string{"b/b.go::useEngine"}) {
		t.Fatalf("callers of Engine.IndexDir = %v", got)
	}
	out := callerAnswer(t, e, "IndexDir")
	if g, _ := out["guidance"].(string); !strings.Contains(g, "2 different symbols") {
		t.Fatalf("bare name guidance = %q", g)
	}
}

// Implementers come from the method sets, not only from the calls seen, and a
// call that may dispatch to a concrete method is counted as uncertain.
func TestCallersListEveryImplementer(t *testing.T) {
	e := relationsProject(t)
	out := callerAnswer(t, e, "Sink.Put")
	got, _ := out["implementers"].([]string)
	if want := []string{"a/a.go::Disk.Put", "a/a.go::Mem.Put"}; !slices.Equal(got, want) {
		t.Fatalf("implementers = %v, want %v", got, want)
	}
	if n, _ := callerAnswer(t, e, "Mem.Put")["uncertain_sites"].(int); n != 1 {
		t.Fatalf("uncertain_sites of Mem.Put = %d, want 1 (the call through Sink)", n)
	}
}
