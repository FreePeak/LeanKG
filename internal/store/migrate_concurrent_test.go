package store

import (
	"context"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
)

// seedPreTenantStore writes a store as it stood before migration 021: the
// ledger and every earlier migration's DDL, plus enough code_elements rows
// that the 021 table rebuild is not instantaneous.
func seedPreTenantStore(t *testing.T, path string) {
	t.Helper()
	s, err := openSQLite(context.Background(), path, RW)
	if err != nil {
		t.Fatalf("seed open: %v", err)
	}
	defer func() { _ = s.Close() }()
	if _, err := s.db.Exec(schemaMigrationsDDL); err != nil {
		t.Fatalf("seed ledger: %v", err)
	}
	for _, m := range migrations {
		if m.version >= 21 {
			continue
		}
		if _, err := s.db.Exec(m.ddl); err != nil {
			t.Fatalf("seed migration %03d %s: %v", m.version, m.name, err)
		}
		if _, err := s.db.Exec(
			`INSERT INTO schema_migrations (version, name, applied_at) VALUES (?, ?, '')`,
			m.version, m.name); err != nil {
			t.Fatalf("seed record %03d: %v", m.version, err)
		}
	}
	tx, err := s.db.Begin()
	if err != nil {
		t.Fatalf("seed begin: %v", err)
	}
	for i := 0; i < 2000; i++ {
		if _, err := tx.Exec(`INSERT INTO code_elements (qualified_name, element_type, name, file_path, line_start, line_end, language)
			VALUES (?, 'function', 'f', 'a.go', 1, 2, 'go')`, "a.go::f"+strconv.Itoa(i)); err != nil {
			t.Fatalf("seed row: %v", err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("seed commit: %v", err)
	}
}

// TestConcurrentFirstMigrateAppliesEachMigrationOnce is the two-process start
// after an upgrade (serve and writer launched together): every handle migrates
// the same pre-021 file at once. Exactly one applies 021; the others wait for
// the write lock, then see the ledger already at the new version and succeed.
func TestConcurrentFirstMigrateAppliesEachMigrationOnce(t *testing.T) {
	const handles = 4
	path := filepath.Join(t.TempDir(), "leankg.db")
	seedPreTenantStore(t, path)

	var applied atomic.Int32
	orig := migrationAppliers[21]
	migrationAppliers[21] = func(ctx context.Context, tx migrationConn) error {
		applied.Add(1)
		return orig(ctx, tx)
	}
	t.Cleanup(func() { migrationAppliers[21] = orig })

	ctx := context.Background()
	stores := make([]*Store, handles)
	for i := range stores {
		s, err := openSQLiteProject(ctx, path, RW, "proj-"+strconv.Itoa(i))
		if err != nil {
			t.Fatalf("open %d: %v", i, err)
		}
		t.Cleanup(func() { _ = s.Close() })
		stores[i] = s
	}

	start := make(chan struct{})
	errs := make([]error, handles)
	var wg sync.WaitGroup
	for i, s := range stores {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			errs[i] = s.Migrate(ctx)
		}()
	}
	close(start)
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Errorf("handle %d: Migrate: %v", i, err)
		}
	}
	if n := applied.Load(); n != 1 {
		t.Errorf("migration 021 applied %d times, want exactly once", n)
	}
	var rows int
	if err := stores[0].db.QueryRow(`SELECT COUNT(*) FROM schema_migrations WHERE version = 21`).Scan(&rows); err != nil || rows != 1 {
		t.Errorf("ledger rows for 021 = %d (err %v), want 1", rows, err)
	}
}
