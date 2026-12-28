package store

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestProjectIDIsStableBeforeAndAfterDirCreation(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "created-later", "proj")
	before := ProjectID(dir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if after := ProjectID(dir); after != before {
		t.Fatalf("ProjectID changed when the directory appeared: %q -> %q", before, after)
	}
}

// TestDefaultStorePathAndOverrides pins the shared-store default and every
// way out of it: LEANKG_HOME moves the shared file, LEANKG_STORE_LAYOUT=project
// restores the per-repository file, and LEANKG_DB_PATH / standalone_db_path win
// over both.
func TestDefaultStorePathAndOverrides(t *testing.T) {
	dir := t.TempDir()
	home := filepath.Join(dir, "home")
	t.Setenv("LEANKG_HOME", home)
	t.Setenv(StoreLayoutEnv, "")
	t.Setenv(StandalonePathEnv, "")

	if got, want := DefaultStorePath(dir), filepath.Join(home, "leankg.db"); got != want {
		t.Fatalf("DefaultStorePath = %q, want the shared %q", got, want)
	}
	t.Setenv(StoreLayoutEnv, StoreLayoutProject)
	if got, want := DefaultStorePath(dir), filepath.Join(dir, ".leankg", "leankg.db"); got != want {
		t.Fatalf("DefaultStorePath with %s=project = %q, want %q", StoreLayoutEnv, got, want)
	}
	override := filepath.Join(dir, "explicit.db")
	t.Setenv(StandalonePathEnv, override)
	if got := SQLitePath(dir); got != override {
		t.Fatalf("SQLitePath = %q, want the %s override %q", got, StandalonePathEnv, override)
	}
}

// TestSharedStoreIsolatesProjects is the tenant contract: two project keys in
// ONE database file write the same qualified names, paths, knowledge ids and
// model stamps, and each handle reads back only its own rows.
func TestSharedStoreIsolatesProjects(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "leankg.db")
	a, err := openSQLiteProject(ctx, path, RW, "project-a")
	if err != nil {
		t.Fatalf("open a: %v", err)
	}
	t.Cleanup(func() { a.Close() })
	if err := a.Migrate(ctx); err != nil {
		t.Fatalf("migrate a: %v", err)
	}
	b, err := openSQLiteProject(ctx, path, RW, "project-b")
	if err != nil {
		t.Fatalf("open b: %v", err)
	}
	t.Cleanup(func() { b.Close() })
	if err := b.Migrate(ctx); err != nil {
		t.Fatalf("migrate b: %v", err)
	}

	el := func(content string) Element {
		return Element{QualifiedName: "same.go::Shared", ElementType: "function", Name: "Shared",
			FilePath: "same.go", LineStart: 1, LineEnd: 2, Language: "go", Content: content}
	}
	if err := a.UpsertElements(ctx, []Element{el("func Shared() { /* a */ }")}); err != nil {
		t.Fatal(err)
	}
	if err := b.UpsertElements(ctx, []Element{el("func Shared() { /* b */ }")}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		s    *Store
		want string
	}{{"a", a, "func Shared() { /* a */ }"}, {"b", b, "func Shared() { /* b */ }"}} {
		got, err := tc.s.FindExact(ctx, "same.go::Shared")
		if err != nil {
			t.Fatalf("%s exact: %v", tc.name, err)
		}
		if len(got) != 1 || got[0].Content != tc.want {
			t.Fatalf("%s exact = %+v, want only its own element", tc.name, got)
		}
		if n, err := tc.s.ElementCount(ctx); err != nil || n != 1 {
			t.Fatalf("%s ElementCount = %d, %v; want 1", tc.name, n, err)
		}
	}

	if err := a.UpsertFiles(ctx, []FileRecord{{Path: "same.go", Size: 1, MtimeNS: 1, ContentHash: "a"}}); err != nil {
		t.Fatal(err)
	}
	if err := b.UpsertFiles(ctx, []FileRecord{{Path: "same.go", Size: 2, MtimeNS: 2, ContentHash: "b"}}); err != nil {
		t.Fatal(err)
	}
	if files, err := a.Files(ctx); err != nil || len(files) != 1 || files[0].ContentHash != "a" {
		t.Fatalf("a Files = %+v, %v; want its own row", files, err)
	}

	for _, tc := range []struct {
		s     *Store
		title string
	}{{a, "alpha in A"}, {b, "beta in B"}} {
		if err := tc.s.KnowledgeEntryUpsert(ctx, KnowledgeEntry{ID: "K-shared", KnowledgeType: "note",
			Title: tc.title, Content: tc.title, Environment: "local", Author: "a", CreatedAt: 1, UpdatedAt: 1}); err != nil {
			t.Fatal(err)
		}
	}
	if got, ok, err := a.KnowledgeEntryByID(ctx, "K-shared"); err != nil || !ok || got.Title != "alpha in A" {
		t.Fatalf("a knowledge by id = %+v, %v, %v; want alpha in A", got, ok, err)
	}
	if hits, err := b.KnowledgeEntriesSearch(ctx, "alpha", "", "", 10); err != nil || len(hits) != 0 {
		t.Fatalf("b search for alpha = %+v, %v; want no cross-project hit", hits, err)
	}

	if err := a.WriteStamp(ctx, ModelStamp{ModelID: "m", Revision: "rev-a", Dimensions: 2, Distance: "cosine", Provider: "local"}); err != nil {
		t.Fatal(err)
	}
	if err := b.WriteStamp(ctx, ModelStamp{ModelID: "m", Revision: "rev-b", Dimensions: 2, Distance: "cosine", Provider: "local"}); err != nil {
		t.Fatal(err)
	}
	if got, err := a.Stamp(ctx, "m"); err != nil || got == nil || got.Revision != "rev-a" {
		t.Fatalf("a stamp = %+v, %v; want rev-a", got, err)
	}
	if got, err := b.Stamp(ctx, "m"); err != nil || got == nil || got.Revision != "rev-b" {
		t.Fatalf("b stamp = %+v, %v; want rev-b", got, err)
	}

	// Watermarks are per project: a write in one never makes the other look
	// fresh.
	seqBBefore, _, err := b.Watermark(ctx)
	if err != nil {
		t.Fatal(err)
	}
	seqABefore, _, err := a.Watermark(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.BumpWatermark(ctx); err != nil {
		t.Fatal(err)
	}
	if seqA, _, err := a.Watermark(ctx); err != nil || seqA != seqABefore+1 {
		t.Fatalf("a watermark = %d, %v; want %d", seqA, err, seqABefore+1)
	}
	if seqB, _, err := b.Watermark(ctx); err != nil || seqB != seqBBefore {
		t.Fatalf("b watermark = %d, %v; want %d unchanged", seqB, err, seqBBefore)
	}
}

// A project new to the shared store finds the keyword rows of the others as the
// current term version wrote them: rewriting them all made its first index take
// as long as the store is large.
func TestNewProjectRewritesNoKeywordRowOfAnother(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "leankg.db")
	open := func(project string) *Store {
		s, err := openSQLiteProject(ctx, path, RW, project)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
		if err := s.Migrate(ctx); err != nil {
			t.Fatal(err)
		}
		return s
	}
	a := open("project-a")
	if err := a.UpsertElements(ctx, []Element{{QualifiedName: "a.go::Alpha", ElementType: "function", Name: "Alpha", FilePath: "a.go", Language: "go", LineStart: 1, LineEnd: 1}}); err != nil {
		t.Fatal(err)
	}
	// The rows of a are taken out: a rewrite of the whole index would put them back.
	if _, err := a.db.ExecContext(ctx, `DELETE FROM elements_fts`); err != nil {
		t.Fatal(err)
	}
	open("project-b")
	var rows int
	if err := a.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM elements_fts_docsize`).Scan(&rows); err != nil || rows != 0 {
		t.Fatalf("a new project rewrote %d keyword rows of another (%v)", rows, err)
	}
}
