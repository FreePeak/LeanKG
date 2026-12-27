package index

// Reading the records of entry points: a fault of one file, and the language of
// the file that a constant is read from.

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/FreePeak/LeanKG/internal/store"
)

func TestEntryReadFaultIsContained(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	src := "import express from 'express'\nconst a = express()\na.get('/x', () => {})\n"
	for _, name := range []string{"bad.ts", "good.ts"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	was := readFileEntries
	t.Cleanup(func() { readFileEntries = was })
	readFileEntries = func(e *entryReader) {
		if e.m.rel == "bad.ts" {
			panic("odd input")
		}
		was(e)
	}
	st, err := store.OpenBackend(ctx, store.OpenOptions{DBPath: filepath.Join(t.TempDir(), "s.db"), Mode: store.RW})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := IndexDir(ctx, st, dir); err != nil {
		t.Fatalf("one bad file stopped the index: %v", err)
	}
	report, err := ReadEntryPoints(ctx, st, map[string]bool{"bad.ts": true, "good.ts": true}, RepoReader(dir), func(string) bool { return false })
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Points) != 1 || report.Points[0].File != "good.ts" || report.Failed != 1 {
		t.Fatalf("points %+v, failed %d; want the route of good.ts and 1 failed file", report.Points, report.Failed)
	}
}

// A constant is read with the flags of the language the index parsed its file
// with, whatever the extension says: "<string>x" is a cast in TypeScript only.
func TestEntryConstantReadsByLanguage(t *testing.T) {
	ctx := context.Background()
	st, err := store.OpenBackend(ctx, store.OpenOptions{DBPath: filepath.Join(t.TempDir(), "s.db"), Mode: store.RW})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	record := entryRecord{Entries: []entryFact{{Kind: EntryHTTP, Verb: "GET", Line: 1, Parts: []entryPart{{Name: "PATH", File: "names.mts", Key: "PATH", Lang: "ts"}}}}}
	if err := st.KVSet(ctx, rootKVNamespace, tsEntryKVKey, "a.ts\t"+record.encode()); err != nil {
		t.Fatal(err)
	}
	read := func(string) ([]byte, bool) {
		return []byte("const cast = <string>'x'\nexport const PATH = '/m'\n"), true
	}
	report, err := ReadEntryPoints(ctx, st, map[string]bool{"a.ts": true}, read, func(string) bool { return false })
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Points) != 1 || report.Points[0].Label != "GET /m" {
		t.Fatalf("points %+v, want GET /m", report.Points)
	}
}
