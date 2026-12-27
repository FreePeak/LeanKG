package store

import (
	"context"
	"maps"
	"path/filepath"
	"slices"
	"testing"
)

// Two paths with one number: the second file is not recorded, so it is read
// from the source, and removing it leaves the first one's rows.
func TestGoUsesSharedFileNumber(t *testing.T) {
	ctx := context.Background()
	number := goFileID
	goFileID = func(string) int64 { return 1 }
	defer func() { goFileID = number }()
	s, err := openSQLite(ctx, filepath.Join(t.TempDir(), "leankg.db"), RW)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	use := []GoUse{{Name: "Ping", Method: true, Call: true, Line: 3}}
	if err := s.ReplaceGoUses(ctx, []GoFileUses{{Path: "a.go", Hash: "h1", Uses: use}, {Path: "b.go", Hash: "h2", Uses: use}}); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteByFile(ctx, "b.go"); err != nil {
		t.Fatal(err)
	}
	marks, err := s.GoUseMarks(ctx)
	if err != nil || !maps.Equal(marks, map[string]string{"a.go": "h1"}) {
		t.Fatalf("marks = %v, %v; want the first file only", marks, err)
	}
	var uses []string
	err = s.EachGoUse(ctx, []string{"Ping"}, func(file string, _ GoUse) { uses = append(uses, file) })
	if err != nil || !slices.Equal(uses, []string{"a.go"}) {
		t.Fatalf("uses = %v, %v; want the first file's one", uses, err)
	}
}
