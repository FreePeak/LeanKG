package core

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// A map asks for hundreds of symbols: the list it gets names what the callers
// and callees answers name, and reads no source to do so.
func TestCallListNamesWhatTheAnswerNames(t *testing.T) {
	t.Setenv("LEANKG_HOME", t.TempDir())
	dir := t.TempDir()
	for rel, src := range map[string]string{
		"go.mod":      "module ex\n\ngo 1.24\n",
		"a/a.go":      "package a\n\ntype Saver interface{ Save() }\n\ntype Disk struct{}\n\nfunc (Disk) Save() {}\n\nfunc Load() {}\n",
		"b/b.go":      "package b\n\nimport \"ex/a\"\n\nfunc One(s a.Saver) { s.Save(); a.Load() }\n\nfunc Load() {}\n",
		"c/c.go":      "package c\n\nimport (\n\t\"ex/a\"\n\t\"ex/b\"\n)\n\nfunc Two() { b.One(a.Disk{}); a.Load(); b.Load() }\n",
		"c/d_test.go": "package c\n\nimport \"testing\"\n\nfunc TestTwo(t *testing.T) { Two() }\n",
	} {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	e := engineAt(t, dir)
	ctx := context.Background()
	if _, err := e.Import(ctx, ImportRequest{Action: "repo", Path: "."}); err != nil {
		t.Fatal(err)
	}
	spy := &contentReads{walkStore: e.st.(walkStore), full: map[string]bool{}}
	listed := 0
	for _, symbol := range []string{"Load", "Save", "a/a.go::Load", "a/a.go::Disk.Save", "a/a.go::Saver.Save", "b/b.go::One", "c/c.go::Two", "nothing_has_this_name"} {
		for _, action := range []string{"callers", "callees"} {
			e.st = spy.walkStore
			want, err := e.Query(ctx, QueryRequest{Action: action, Query: symbol, Limit: graphCallerLimit})
			if err != nil {
				t.Fatal(err)
			}
			e.st = spy
			clear(spy.full)
			got, err := e.CallList(ctx, symbol, action == "callers")
			if err != nil {
				t.Fatal(err)
			}
			if len(spy.full) > 0 {
				t.Errorf("%s %s: read the text of %v", action, symbol, spy.full)
			}
			names, _ := want[action].([]string)
			resolved, _ := want["resolved"].(bool)
			seeds, _ := want["seeds"].([]string)
			counts, _ := want["seed_counts"].(map[string]int)
			uncertain, _ := want["uncertain_sites"].(int)
			if !resolved {
				seeds, counts = nil, nil
			}
			if !slices.Equal(got.Names, names) || !slices.Equal(got.Seeds, seeds) || !maps.Equal(got.Counts, counts) || got.Uncertain != uncertain || got.Truncated {
				t.Errorf("%s %s: %+v, the answer has names %v, seeds %v, counts %v, uncertain %d", action, symbol, got, names, seeds, counts, uncertain)
			}
			listed += len(got.Names)
		}
	}
	if listed == 0 {
		t.Fatal("the fixture has no call")
	}
}
