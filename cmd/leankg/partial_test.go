package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestIndexLineNamesPartlyReadFiles: the index summary counts the Go files read
// only in part and names up to three.
func TestIndexLineNamesPartlyReadFiles(t *testing.T) {
	t.Setenv("LEANKG_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	for _, name := range []string{"a.go", "b.go", "c.go", "d.go"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("package p\n\nfunc Broken( {\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var out bytes.Buffer
	if err := runIndex(context.Background(), &out, "", dir, "", "", ""); err != nil {
		t.Fatal(err)
	}
	if want := " partial=4 (a.go, b.go, c.go)\n"; !strings.Contains(out.String(), want) {
		t.Fatalf("index output lacks %q: %s", want, out.String())
	}
}
