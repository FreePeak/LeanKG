//go:build tstree

package core

import (
	"context"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/gitobj/gittest"
)

// A file no parser read may hold a call: the search by name reads it too, and a
// file left out of the index is named.
func TestCallersNameTheFilesNotParsed(t *testing.T) {
	dir := t.TempDir()
	gittest.WriteFile(t, dir, "a/A.java", "class A { void target() {} }\n")
	gittest.WriteFile(t, dir, "a/Deep.java", "class D { void f() { target(); x = "+strings.Repeat("(", 100_000)+"\n")
	gittest.WriteFile(t, dir, "a/Other.java", "class O { void f() { x = "+strings.Repeat("(", 100_000)+"\n")
	gittest.WriteFile(t, dir, "a/Big.java", "class B { void f() { target(); } }\n// "+strings.Repeat("x", 1<<20)+"\n")
	e := indexedEngine(t, dir)
	res, err := e.Relations(context.Background(), "callers", "a/A.java::A.target", 0, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	possible := strings.Join(res.Possible, "\n")
	if !res.Unverified || !strings.Contains(possible, "a/Deep.java:1 ") || !strings.Contains(res.Note, "a/Big.java") || strings.Contains(possible+res.Note, "a/Other.java") {
		t.Fatalf("unverified = %v, possible = %q, note = %q; want the files that hold the name", res.Unverified, possible, res.Note)
	}
}
