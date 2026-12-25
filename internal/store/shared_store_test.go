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

// openSharedPair opens two projects on one shared store file. Only the first
// is migrated: the second is registered but has never been written.
func openSharedPair(t *testing.T) (a, b *Store) {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "leankg.db")
	a, err := openSQLiteProject(ctx, path, RW, "project-a")
	if err != nil {
		t.Fatalf("open a: %v", err)
	}
	t.Cleanup(func() { _ = a.Close() })
	if err := a.Migrate(ctx); err != nil {
		t.Fatalf("migrate a: %v", err)
	}
	b, err = openSQLiteProject(ctx, path, RW, "project-b")
	if err != nil {
		t.Fatalf("open b: %v", err)
	}
	t.Cleanup(func() { _ = b.Close() })
	return a, b
}

// TestFTSBackfillStaysInsideTheProject pins the scope of the FTS backfill: its
// done-marker is per project, so its work must be too. Rebuilding every
// project's rows made the first open of each new project cost as much as the
// whole shared store.
func TestFTSBackfillStaysInsideTheProject(t *testing.T) {
	ctx := context.Background()
	a, b := openSharedPair(t)
	if err := a.UpsertElements(ctx, []Element{{QualifiedName: "a.go::RotateStagingCredentials", ElementType: "function",
		Name: "RotateStagingCredentials", FilePath: "a.go", Language: "go", Content: "func RotateStagingCredentials() {}"}}); err != nil {
		t.Fatal(err)
	}
	// Take a's FTS row back to the old terms, so a rebuild is observable.
	if _, err := a.db.Exec(`DELETE FROM elements_fts`); err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.Exec(`INSERT INTO elements_fts (rowid, name, qualified_name, content) SELECT id, name, qualified_name, content FROM code_elements`); err != nil {
		t.Fatal(err)
	}
	if err := a.KVSet(ctx, "fts", "terms_version", "0"); err != nil {
		t.Fatal(err)
	}

	if err := b.Migrate(ctx); err != nil {
		t.Fatalf("migrate b: %v", err)
	}
	if hits, _, err := a.FindFuzzy(ctx, "staging", 5); err != nil || len(hits) != 0 {
		t.Fatalf("first open of b rebuilt a's FTS rows: %d hits, %v", len(hits), err)
	}
	if err := a.Migrate(ctx); err != nil {
		t.Fatalf("migrate a: %v", err)
	}
	if hits, _, err := a.FindFuzzy(ctx, "staging", 5); err != nil || len(hits) != 1 {
		t.Fatalf("a's own backfill: %d hits, %v; want 1", len(hits), err)
	}
}

// TestWatermarkOfAnUnwrittenProjectIsZero pins that a project with no row in
// the shared store reads as sequence 0, the value Migrate seeds, and that the
// read writes nothing.
func TestWatermarkOfAnUnwrittenProjectIsZero(t *testing.T) {
	ctx := context.Background()
	_, b := openSharedPair(t)
	seq, at, err := b.Watermark(ctx)
	if err != nil || seq != 0 || at != 0 {
		t.Fatalf("Watermark = %d, %d, %v; want 0, 0, nil", seq, at, err)
	}
	var n int
	if err := b.db.QueryRow(`SELECT COUNT(*) FROM write_watermark WHERE project_id = 'project-b'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("the read left %d watermark rows, %v; want 0", n, err)
	}
}
