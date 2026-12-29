package index

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A //line directive renames positions for compiler messages only. Element line
// ranges and content must come from the file as it is on disk.
func TestIndexIgnoresGoLineDirectives(t *testing.T) {
	dir := writeTree(t, map[string]string{
		"gen.go": "package gen\n\n//line template.tmpl:900\nfunc Render() {}\n",
	})
	st := newParityStore(t)
	index(t, st, dir)

	el := mustFind(t, st, "gen.go::Render")
	if el.LineStart != 4 || el.LineEnd != 4 || !strings.Contains(el.Content, "func Render") {
		t.Fatalf("lines %d-%d content %q, want line 4 holding func Render", el.LineStart, el.LineEnd, el.Content)
	}
}

// A file whose extractor panics is skipped and counted; the run goes on and the
// file's previous rows are removed, not left to read as current.
func TestIndexSkipsFileWhoseExtractorPanics(t *testing.T) {
	dir := writeTree(t, map[string]string{
		"bad.go":  "package p\n\nfunc Before() {}\n",
		"good.go": "package p\n\nfunc Good() {}\n",
	})
	st := newParityStore(t)
	index(t, st, dir)

	real := extractElements
	t.Cleanup(func() { extractElements = real })
	extractElements = func(ctx context.Context, rel string, src []byte, lang string) (fileElements, error) {
		if rel == "bad.go" {
			var none []string
			_ = none[3]
		}
		return real(ctx, rel, src, lang)
	}
	if err := os.WriteFile(filepath.Join(dir, "bad.go"), []byte("package p\n\nfunc After() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	for run := 1; run <= 2; run++ { // a skipped file is retried, so every run reports it
		res := index(t, st, dir)
		if res.Failed != 1 {
			t.Fatalf("run %d: Failed = %d, want 1", run, res.Failed)
		}
	}
	mustFind(t, st, "good.go::Good")
	els, err := st.Elements(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range els {
		if e.FilePath == "bad.go" {
			t.Fatalf("stale or partial row of the skipped file: %s", e.QualifiedName)
		}
	}
}

// An unreadable file is one bad file too.
func TestIndexSkipsUnreadableFile(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads every file")
	}
	dir := writeTree(t, map[string]string{
		"locked.go": "package p\n\nfunc Locked() {}\n",
		"open.go":   "package p\n\nfunc Open() {}\n",
	})
	if err := os.Chmod(filepath.Join(dir, "locked.go"), 0); err != nil {
		t.Fatal(err)
	}
	st := newParityStore(t)
	res := index(t, st, dir)
	if res.Failed != 1 || res.Files != 1 {
		t.Fatalf("Failed = %d, Files = %d, want 1 and 1", res.Failed, res.Files)
	}
	mustFind(t, st, "open.go::Open")
}
