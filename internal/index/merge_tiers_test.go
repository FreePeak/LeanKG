package index

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/wordset"
)

// TypeScript and JavaScript go through internal/jsts in every build, so this
// holds with and without -tags tstree. The module element and the edge out of it
// are jsts's: no grammar makes them.
func TestBothBuildsReadScriptsTheSameWay(t *testing.T) {
	const src = "export class A {\n  run() {}\n}\nexport function make() {\n  return new A()\n}\nmake()\n"
	for _, file := range []string{"a.ts", "a.tsx", "a.js", "a.jsx"} {
		fe := extractAs(t, file, []byte(src), extLang[extOf(file)])
		if fe.script == nil {
			t.Fatalf("%s: not read by jsts", file)
		}
		var got []string
		for _, e := range fe.toStore() {
			got = append(got, e.ElementType+" "+e.Name)
		}
		slices.Sort(got)
		want := []string{"class A", "function make", "method run", "module (module)"}
		if !slices.Equal(got, want) {
			t.Fatalf("%s: elements = %q, want %q", file, got, want)
		}
	}
}

// A script not parsed to its end is read in part, as a Go file is: it is not
// also listed with the files no parser read.
func TestAScriptReadInPartIsNotListedAsUnparsed(t *testing.T) {
	ctx := context.Background()
	st, dir := openIndexStore(t), t.TempDir()
	putFiles(t, dir, map[string]string{"a.ts": "export function ok() {}\nconst s = `never closed\n"})
	res, err := IndexDir(ctx, st, dir)
	if err != nil {
		t.Fatal(err)
	}
	partial, err := PartialFiles(ctx, st)
	if err != nil {
		t.Fatal(err)
	}
	unparsed, err := Unparsed(ctx, st)
	if err != nil {
		t.Fatal(err)
	}
	if res.ParseFallbacks != 1 || !slices.Equal(partial, []string{"a.ts"}) || len(unparsed) != 0 {
		t.Fatalf("fallbacks = %d, partial = %q, unparsed = %q", res.ParseFallbacks, partial, unparsed)
	}
}

func TestOversizeListsEveryLanguageAnAnswerSearches(t *testing.T) {
	dir := t.TempDir()
	big := strings.Repeat("x\n", maxIndexFileBytes)
	putFiles(t, dir, map[string]string{
		"A.java": big, "a.kt": big, "a.swift": big, "a.m": big, "a.dart": big, "a.ts": big, "a.js": big,
		"a.go": strings.Repeat("x\n", 4*maxIndexFileBytes+1), "a.rs": big, "b.mjs": "x\n", "b.vue": "x\n",
		"small.go": big, "small.java": "x\n",
	})
	got, err := Oversize(dir, wordset.Open(dir).Dir)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"A.java", "a.dart", "a.go", "a.js", "a.kt", "a.m", "a.swift", "a.ts", "b.mjs", "b.vue"}
	if !slices.Equal(got, want) {
		t.Fatalf("Oversize = %q, want %q", got, want)
	}
}
