//go:build tstree

package index

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestFileTooDeepForTheParserIsRecordedAsNotParsed(t *testing.T) {
	ctx := context.Background()
	st, dir := openIndexStore(t), t.TempDir()
	deep := "fun target() {}\nval x = " + strings.Repeat("[", 100_000) + "\n"
	putFiles(t, dir, map[string]string{"a/Deep.kt": deep, "a/Ok.kt": "fun fine() {}\n"})
	check := func(step string, want []string, fallbacks int) {
		t.Helper()
		res, err := IndexDir(ctx, st, dir)
		if err != nil {
			t.Fatalf("%s: %v", step, err)
		}
		got, err := Unparsed(ctx, st)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got, want) || res.ParseFallbacks != fallbacks {
			t.Fatalf("%s: unparsed = %v, fallbacks = %d; want %v, %d", step, got, res.ParseFallbacks, want, fallbacks)
		}
	}
	check("first run", []string{"a/Deep.kt"}, 1)
	check("no change", []string{"a/Deep.kt"}, 0)
	putFiles(t, dir, map[string]string{"a/Deep.kt": "fun target() {}\n"})
	check("repaired", nil, 0)
	putFiles(t, dir, map[string]string{"a/Deep.kt": deep})
	check("broken again", []string{"a/Deep.kt"}, 1)
	if err := os.Remove(filepath.Join(dir, "a/Deep.kt")); err != nil {
		t.Fatal(err)
	}
	check("removed", nil, 0)
}
