package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

// openAndMigrate is one server start against the store at path.
func openAndMigrate(ctx context.Context, path, project string) error {
	s, err := openSQLiteProject(ctx, path, RW, project)
	if err != nil {
		return err
	}
	return errors.Join(s.Migrate(ctx), s.Close())
}

// atOnce releases n calls of fn at the same moment and fails the test when any
// of them fails.
func atOnce(t *testing.T, n int, fn func(i int) error) {
	t.Helper()
	start := make(chan struct{})
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			errs[i] = fn(i)
		}()
	}
	close(start)
	wg.Wait()
	var failed []error
	for _, err := range errs {
		if err != nil {
			failed = append(failed, err)
		}
	}
	if len(failed) > 0 {
		t.Fatalf("%d of %d failed, first: %v", len(failed), n, failed[0])
	}
}

// openHandles opens one handle per project before any of them does anything, so
// that a test can release one step of Migrate on all of them together.
func openHandles(t *testing.T, path string, projects ...string) []*Store {
	t.Helper()
	handles := make([]*Store, len(projects))
	for i, p := range projects {
		s, err := openSQLiteProject(context.Background(), path, RW, p)
		if err != nil {
			t.Fatalf("open %s: %v", p, err)
		}
		t.Cleanup(func() { _ = s.Close() })
		handles[i] = s
	}
	return handles
}

// openRaw opens the store file without this package, the way an older binary
// or an inspecting test does.
func openRaw(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(10000)&_pragma=journal_mode(WAL)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func queryInt(t *testing.T, db *sql.DB, query string) int {
	t.Helper()
	var n int
	if err := db.QueryRow(query).Scan(&n); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return n
}

// Servers that start together on a fresh store each open and migrate it: all of
// them must succeed, and the file must be what one start would have made.
func TestConcurrentFirstOpenAndMigrate(t *testing.T) {
	ctx := context.Background()
	for range 5 {
		path := filepath.Join(t.TempDir(), "leankg.db")
		atOnce(t, 6, func(int) error { return openAndMigrate(ctx, path, "p") })

		db := openRaw(t, path)
		if n := queryInt(t, db, `SELECT COUNT(*) FROM schema_migrations`); n != len(migrations) {
			t.Fatalf("ledger rows = %d, want %d", n, len(migrations))
		}
		if n := queryInt(t, db, `PRAGMA page_size`); n != DefaultPageSize {
			t.Fatalf("page_size = %d, want %d", n, DefaultPageSize)
		}
		var mode string
		if err := db.QueryRow(`PRAGMA journal_mode`).Scan(&mode); err != nil || mode != "wal" {
			t.Fatalf("journal_mode = %q (err %v), want wal", mode, err)
		}
	}
}

// Another process, here one with an older binary's connection settings, holds
// the write lock for as long as it indexes. A start with nothing pending must
// not wait for it, and neither must a reader.
func TestStartWithNothingPendingDoesNotWaitForAWriter(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "leankg.db")
	if err := openAndMigrate(ctx, path, "p"); err != nil {
		t.Fatalf("first start: %v", err)
	}
	tx, err := openRaw(t, path).BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `INSERT INTO kv (project_id, key, value) VALUES ('old', 'k', 'v')`); err != nil {
		t.Fatalf("old writer: %v", err)
	}

	if err := openAndMigrate(ctx, path, "p"); err != nil {
		t.Errorf("start while another process writes: %v", err)
	}
	reader, err := openSQLiteProject(ctx, path, RO, "p")
	if err != nil {
		t.Fatalf("read-only open while another process writes: %v", err)
	}
	defer func() { _ = reader.Close() }()
	if _, err := reader.ElementCount(ctx); err != nil {
		t.Errorf("read while another process writes: %v", err)
	}
}

// A store from the one-file-per-repo layout is claimed by one project as a
// whole, however many projects open it at once.
func TestConcurrentStartsAdoptLegacyRowsForOneProject(t *testing.T) {
	ctx := context.Background()
	for round := range 20 {
		path := filepath.Join(t.TempDir(), "leankg.db")
		if err := openAndMigrate(ctx, path, "seed"); err != nil {
			t.Fatalf("seed: %v", err)
		}
		legacy, err := openSQLiteProject(ctx, path, RW, "")
		if err != nil {
			t.Fatal(err)
		}
		if err := legacy.UpsertElements(ctx, []Element{{QualifiedName: "a.go::f", ElementType: "function", Name: "f", FilePath: "a.go", Language: "go"}}); err != nil {
			t.Fatal(err)
		}
		if err := legacy.UpsertRelationships(ctx, []Relationship{{Source: "a.go::f", Target: "a.go::g", RelType: "calls"}}); err != nil {
			t.Fatal(err)
		}
		if err := legacy.Close(); err != nil {
			t.Fatal(err)
		}
		db := openRaw(t, path)
		if _, err := db.Exec(`DELETE FROM write_watermark; DELETE FROM kv;
			INSERT INTO code_files (project_id, path, size, mtime_ns, content_hash, indexed_at) VALUES ('', 'a.go', 1, 1, 'h', '')`); err != nil {
			t.Fatalf("seed legacy rows: %v", err)
		}

		handles := openHandles(t, path, "a", "b", "c", "d", "e", "f")
		atOnce(t, len(handles), func(i int) error { return handles[i].adoptLegacyRows(ctx) })

		const owners = `(SELECT project_id FROM graph_project UNION ALL
			SELECT project_id FROM code_files)`
		if n := queryInt(t, db, `SELECT COUNT(DISTINCT project_id) FROM `+owners); n != 1 {
			t.Fatalf("round %d: legacy rows split between %d projects", round, n)
		}
		if n := queryInt(t, db, `SELECT COUNT(*) FROM `+owners+` WHERE project_id = ''`); n != 0 {
			t.Fatalf("round %d: %d legacy rows not adopted", round, n)
		}
	}
}

// Starts that find the FTS terms out of date rebuild them once, not once each:
// every rebuild holds the write lock for the whole table.
func TestConcurrentStartsBackfillFTSTermsOnce(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "leankg.db")
	if err := openAndMigrate(ctx, path, "p"); err != nil {
		t.Fatalf("seed: %v", err)
	}
	seed, err := openSQLiteProject(ctx, path, RW, "p")
	if err != nil {
		t.Fatal(err)
	}
	els := make([]Element, 2000)
	for i := range els {
		els[i] = Element{QualifiedName: fmt.Sprintf("a.go::f%d", i), ElementType: "function", Name: "f", FilePath: "a.go", Language: "go"}
	}
	if err := seed.UpsertElements(ctx, els); err != nil {
		t.Fatalf("seed rows: %v", err)
	}
	if err := seed.Close(); err != nil {
		t.Fatal(err)
	}
	db := openRaw(t, path)
	if _, err := db.Exec(`DELETE FROM kv`); err != nil {
		t.Fatal(err)
	}
	// A rebuild is what bumps the watermark here.
	before := queryInt(t, db, `SELECT seq FROM write_watermark WHERE project_id = 'p'`)

	handles := openHandles(t, path, "p", "p", "p", "p", "p", "p")
	atOnce(t, len(handles), func(i int) error { return handles[i].backfillFTSTerms(ctx) })

	if n := queryInt(t, db, `SELECT seq FROM write_watermark WHERE project_id = 'p'`) - before; n != 1 {
		t.Errorf("FTS terms rebuilt %d times, want once", n)
	}
}

// The shared store lives outside the project, so starting on a read-only
// project works and writes nothing into it.
func TestConcurrentFirstStartOfAReadOnlyProject(t *testing.T) {
	ctx := context.Background()
	t.Setenv("LEANKG_HOME", t.TempDir())
	t.Setenv("LEANKG_STORE_LAYOUT", "")
	project := t.TempDir()
	if err := os.Chmod(project, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(project, 0o755) })

	atOnce(t, 6, func(int) error {
		b, err := OpenBackend(ctx, OpenOptions{ProjectDir: project, Mode: RW})
		if err != nil {
			return err
		}
		return errors.Join(b.Migrate(ctx), b.Close())
	})

	entries, err := os.ReadDir(project)
	if err != nil || len(entries) != 0 {
		t.Errorf("project directory has %d entries (err %v), want none", len(entries), err)
	}
}
