package store

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/FreePeak/LeanKG/internal/gitobj/gittest"
)

// oldTerms leaves every keyword row as an earlier term version wrote it: without
// the text.
func oldTerms(t *testing.T, s *Store) {
	t.Helper()
	for _, q := range []string{
		`DELETE FROM elements_fts`,
		`INSERT INTO elements_fts (rowid, name, qualified_name, content) SELECT id, name, qualified_name, '' FROM code_elements`,
		`DELETE FROM kv WHERE key = 'fts' || char(31) || 'terms_version'`,
	} {
		if _, err := s.db.ExecContext(context.Background(), q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
}

func TestNewSearchTermsRewriteTheRowsOfTextGitHolds(t *testing.T) {
	ctx := context.Background()
	s, _, _ := previousStore(t)
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	oldTerms(t, s)
	if err := s.backfillFTSTerms(ctx); err != nil {
		t.Fatal(err)
	}
	answers(t, s) // fails unless "gate" finds both texts again
	if v, _, err := s.KVGet(ctx, IndexKVNamespace, IncompleteKVKey); err != nil || v != "" {
		t.Fatalf("every text was read, yet the store is marked %q (%v)", v, err)
	}
}

func TestNewSearchTermsMarkTheStoreWhenABlobIsGone(t *testing.T) {
	ctx := context.Background()
	s, root, _ := previousStore(t)
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.KVSet(ctx, IndexKVNamespace, "extractor_version", "7"); err != nil {
		t.Fatal(err)
	}
	oid := gittest.Git(t, root, "rev-parse", "HEAD:b.go")
	gittest.WriteFile(t, root, "b.go", "package a\n")
	if err := os.Remove(filepath.Join(root, ".git", "objects", oid[:2], oid[2:])); err != nil {
		t.Fatal(err)
	}
	s.gitText.close()
	s.gitText = gitText{}
	oldTerms(t, s)
	if err := s.backfillFTSTerms(ctx); err != nil {
		t.Fatal(err)
	}
	if v, _, err := s.KVGet(ctx, IndexKVNamespace, IncompleteKVKey); err != nil || v == "" {
		t.Fatalf("the store is not marked incomplete: %q (%v)", v, err)
	}
	if v, ok, err := s.KVGet(ctx, IndexKVNamespace, "extractor_version"); err != nil || ok && v != "" {
		t.Fatalf("the next run would keep the files: extractor version %q (%v)", v, err)
	}
}

func TestTextThatStartsWithTheBlobMarkIsItself(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)
	want := map[string]string{"m.go::bare": blobMark, "m.go::more": blobMark + "\x14more"}
	var els []Element
	for name, text := range want {
		els = append(els, Element{QualifiedName: name, ElementType: "function", Name: name[6:], FilePath: "m.go",
			Language: "go", LineStart: 1, LineEnd: 1, Content: text})
	}
	if err := s.UpsertElements(ctx, els); err != nil {
		t.Fatal(err)
	}
	got, err := s.Elements(ctx)
	if err != nil || len(got) != 2 {
		t.Fatalf("Elements: %d, %v", len(got), err)
	}
	for _, e := range got {
		if e.Content != want[e.QualifiedName] {
			t.Fatalf("%s: %q", e.QualifiedName, e.Content)
		}
	}
}
