// Package store is the SQLite storage layer of the Go engine. One shared store
// file (DefaultDBPath, $LEANKG_HOME/leankg.db) holds every project, and each
// row of project-owned data carries a project_id so one project's reads never
// see another's. LEANKG_STORE_LAYOUT=project keeps the old one-file-per-repo
// layout at <project>/.leankg/leankg.db.
//
// The PostgreSQL backend keeps its schema-per-project layout; project_id is
// the SQLite equivalent of that schema name (both derive from the same digest
// of the canonical project directory — see ProjectID).
//
// Design:
//   - SQLite WAL mode gives real writer/reader separation: RW handles run with
//     WAL + busy_timeout; readers open mode=ro and never block the writer.
//   - Freshness is DB-resident: every write commit bumps write_watermark.seq.
//     There are no in-memory TTL caches — the per-process cache-race bug class
//     (Rust #350, C4 TOCTOU) is structurally gone.
//   - Vectors are float32 BLOBs with in-process cosine (documented ceiling;
//     upgrade path: sqlite-vec). ModelStamp pins every vector collection.
package store

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	_ "modernc.org/sqlite"
)

// Mode controls how the store is opened.
type Mode int

const (
	// RW opens read-write with WAL enabled (writer role).
	RW Mode = iota
	// RO opens read-only (reader role); safe alongside a live writer.
	RO
)

// Store is a handle to one project's slice of the SQLite store.
type Store struct {
	db      *sql.DB
	mode    Mode
	path    string
	project string
}

// Project returns the tenant key this handle reads and writes.
func (s *Store) Project() string { return s.project }

// openSQLite opens the store at path for the standalone tenant. It is the
// direct-open entry tests and tools use when no project directory is involved.
func openSQLite(ctx context.Context, path string, mode Mode) (*Store, error) {
	return openSQLiteProject(ctx, path, mode, StandaloneProjectID)
}

// openSQLiteProject opens (creating if needed in RW mode) the store at path
// for one project. project is the tenant key (ProjectID) every row of
// project-owned data is scoped to.
func openSQLiteProject(ctx context.Context, path string, mode Mode, project string) (*Store, error) {
	if mode == RO {
		if _, err := os.Stat(path); err != nil {
			return nil, fmt.Errorf("store: read-only open of missing store %s: %w", path, err)
		}
	} else if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("store: create store dir: %w", err)
	}

	dsn := "file:" + path + "?_pragma=busy_timeout(10000)"
	newFile := false
	if mode == RO {
		dsn += "&_pragma=query_only(ON)"
	} else {
		// An EXISTING store keeps its page size: SQLite adopts a new one
		// only while a VACUUM rewrites the file, and that rewrite is the
		// operator's call (UpgradePageSize), never this package's.
		newFile = newStoreFile(path)
		if !newFile {
			dsn += "&_pragma=journal_mode(WAL)"
		}
		dsn += "&_pragma=foreign_keys(ON)&_pragma=synchronous(NORMAL)"
		// A transaction takes the write lock when it begins, where
		// busy_timeout applies. A deferred one that reads before it writes
		// fails with SQLITE_BUSY at once when another process committed in
		// between, which two projects indexing into the shared store do.
		dsn += "&_txlock=immediate"
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("store: open %s: %w", path, err)
	}
	// SQLite handles are cheap; serialize writes through one conn to keep
	// batch transactions deadlock-free under modernc's driver.
	db.SetMaxOpenConns(1)
	if newFile {
		// A NEW store is created with the larger page size, so a vector row
		// no longer owns a whole page (see DefaultPageSize for the
		// arithmetic and the measured saving).
		//
		// The order is the whole trick: SQLite keeps the page size in the
		// file header, and switching the database into WAL writes that
		// header — so the page size has to be set BEFORE the journal mode,
		// which is why a NEW store does not take journal_mode from the DSN
		// (the driver's pragmas run at connect, before this code can set
		// the page size on an empty file).
		if _, err := db.ExecContext(ctx, "PRAGMA page_size = "+strconv.Itoa(DefaultPageSize)); err != nil {
			db.Close()
			return nil, fmt.Errorf("store: set page size: %w", err)
		}
		if _, err := db.ExecContext(ctx, "PRAGMA journal_mode = WAL"); err != nil {
			db.Close()
			return nil, fmt.Errorf("store: enable WAL: %w", err)
		}
	}
	s := &Store{db: db, mode: mode, path: path, project: project}
	return s, nil
}

// Close closes the underlying database.
func (s *Store) Close() error { return s.db.Close() }

// Path returns the store file path.
func (s *Store) Path() string { return s.path }

// newStoreFile reports whether path is a database file that does not exist
// yet (or is an empty placeholder). SQLite takes the page size from the first
// write to the file, so only such a file can be created with a chosen page
// size; an existing database keeps the one it was created with.
func newStoreFile(path string) bool {
	fi, err := os.Stat(path)
	return err != nil || fi.Size() == 0
}

// Mode reports how the store was opened.
func (s *Store) Mode() Mode { return s.mode }

// String renders the mode for status output.
func (m Mode) String() string {
	if m == RO {
		return "read-only"
	}
	return "read-write"
}

// Migrate applies all pending migrations (RW only). Migrations are applied in
// order and recorded in schema_migrations; each runs inside one transaction
// that holds the write lock (see applyMigration).
func (s *Store) Migrate(ctx context.Context) error {
	if err := migrateModeError(s.mode); err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, schemaMigrationsDDL); err != nil {
		return fmt.Errorf("store: ensure schema_migrations: %w", err)
	}
	for _, m := range migrations {
		if err := s.applyMigration(ctx, m); err != nil {
			return err
		}
	}
	if err := s.adoptLegacyRows(ctx); err != nil {
		return err
	}
	var watermarks int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'write_watermark'`).Scan(&watermarks); err != nil {
		return fmt.Errorf("store: probe watermark table: %w", err)
	}
	if watermarks > 0 {
		if _, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO write_watermark (project_id, seq, at) VALUES (?, 0, 0)`, s.project); err != nil {
			return fmt.Errorf("store: seed watermark: %w", err)
		}
	}
	return s.backfillFTSTerms(ctx)
}

// migrationConn is what a migration applier runs its statements on: the one
// connection that holds the write lock. *sql.Conn satisfies it.
type migrationConn interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// withWriteLock runs fn inside one transaction that holds the write lock from
// its first statement (BEGIN IMMEDIATE). Two processes can open the same store
// for the first time after an upgrade (serve and writer started together); a
// deferred transaction that reads before it writes fails at once with
// SQLITE_BUSY when the other process commits in between, but BEGIN IMMEDIATE
// waits out the busy_timeout for the first process to finish. fn must read
// whatever it re-checks AFTER the lock is held, and must use only conn: the
// store has a single connection, so s.db would deadlock.
func (s *Store) withWriteLock(ctx context.Context, fn func(conn migrationConn) error) error {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	if _, err := conn.ExecContext(ctx, `BEGIN IMMEDIATE`); err != nil {
		return fmt.Errorf("store: take write lock: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			// Not ctx: a cancelled context must still release the lock.
			_, _ = conn.ExecContext(context.Background(), `ROLLBACK`)
		}
	}()
	if err := fn(conn); err != nil {
		return err
	}
	if _, err := conn.ExecContext(ctx, `COMMIT`); err != nil {
		return fmt.Errorf("store: commit: %w", err)
	}
	committed = true
	return nil
}

// applyMigration applies one pending migration under the write lock. The
// ledger is read after the lock is held, so the process that waited finds the
// version already recorded and applies nothing. The migration and its ledger
// row commit or roll back together.
func (s *Store) applyMigration(ctx context.Context, m migration) error {
	return s.withWriteLock(ctx, func(conn migrationConn) error {
		var done int
		if err := conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations WHERE version = ?`, m.version).Scan(&done); err != nil {
			return err
		}
		if done == 1 {
			return nil
		}
		var err error
		if apply := migrationAppliers[m.version]; apply != nil {
			err = apply(ctx, conn)
		} else {
			_, err = conn.ExecContext(ctx, m.ddl)
		}
		if err != nil {
			return fmt.Errorf("store: migration %03d %s: %w", m.version, m.name, err)
		}
		if _, err := conn.ExecContext(ctx, `INSERT INTO schema_migrations (version, name, applied_at) VALUES (?, ?, strftime('%Y-%m-%dT%H:%M:%fZ','now'))`, m.version, m.name); err != nil {
			return fmt.Errorf("store: record migration %03d: %w", m.version, err)
		}
		return nil
	})
}

// adoptLegacyRows claims rows written before the store became shared: a
// per-project store from the one-file-per-repo layout has project_id ” on
// every row. They belong to the project opening the file, so they are stamped
// with its id — but only when the file holds no OTHER project's rows, so a
// shared store can never absorb one project's legacy rows into another.
//
// The probe is indexed, so a store that was created after the migration pays
// one cheap lookup per table.
func (s *Store) adoptLegacyRows(ctx context.Context) error {
	if s.mode == RO {
		return nil
	}
	tables, err := s.legacyTables(ctx)
	if err != nil {
		return err
	}
	if len(tables) == 0 {
		return nil
	}
	owned, err := s.hasOtherProjectRows(ctx, tables)
	if err != nil {
		return err
	}
	if owned {
		return nil
	}
	for _, table := range tables {
		if _, err := s.db.ExecContext(ctx, `UPDATE `+table+` SET project_id = ? WHERE project_id = ''`, s.project); err != nil {
			return fmt.Errorf("store: adopt legacy rows in %s: %w", table, err)
		}
	}
	return nil
}

// legacyScopedTables are the tables that carried project-owned rows before
// project_id existed (migration 21 added it).
var legacyScopedTables = []string{
	"code_elements", "relationships", "code_files", "emb_stamp",
	"embedding_state", "embedding_vectors", "embed_runs", "context_metrics",
	"file_summaries", "knowledge_entries", "incidents", "service_metadata",
	"env_snapshots", "kv", "write_watermark",
}

// legacyTables returns the scoped tables that hold at least one row with an
// empty project_id. A table that does not exist in this store (a partial
// synthetic schema) is skipped, never an error.
func (s *Store) legacyTables(ctx context.Context) ([]string, error) {
	var out []string
	for _, table := range legacyScopedTables {
		var n int
		err := s.db.QueryRowContext(ctx, `SELECT 1 FROM `+table+` WHERE project_id = '' LIMIT 1`).Scan(&n)
		switch {
		case err == nil:
			out = append(out, table)
		case err == sql.ErrNoRows, isNoSuchTable(err):
			continue
		default:
			return nil, fmt.Errorf("store: probe legacy rows in %s: %w", table, err)
		}
	}
	return out, nil
}

func (s *Store) hasOtherProjectRows(ctx context.Context, tables []string) (bool, error) {
	for _, table := range tables {
		var n int
		err := s.db.QueryRowContext(ctx, `SELECT 1 FROM `+table+` WHERE project_id NOT IN ('', ?) LIMIT 1`, s.project).Scan(&n)
		switch {
		case err == nil:
			return true, nil
		case err == sql.ErrNoRows, isNoSuchTable(err):
			continue
		default:
			return false, fmt.Errorf("store: probe foreign rows in %s: %w", table, err)
		}
	}
	return false, nil
}

// ftsTermsVersion versions what ftsContent writes; bump it when that changes
// so existing stores rebuild their FTS rows once (a schema migration cannot:
// the identifier split is Go code, not SQL).
const ftsTermsVersion = "1"

// backfillFTSTerms rebuilds every elements_fts row with the current
// ftsContent once per ftsTermsVersion (RS-13: identifier-split names). Rows
// written after this point already carry the terms; an unchanged file is
// never re-extracted, so without this pass an existing store would keep the
// old rows until each file changed.
func (s *Store) backfillFTSTerms(ctx context.Context) error {
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE name IN ('kv','elements_fts','code_elements')`).Scan(&n); err != nil {
		return err
	}
	if n < 3 {
		return nil // a partial (synthetic upgrade-test) schema: nothing to rebuild
	}
	if v, ok, err := s.KVGet(ctx, "fts", "terms_version"); err != nil {
		return err
	} else if ok && v == ftsTermsVersion {
		return nil
	}
	err := s.withWriteLock(ctx, func(conn migrationConn) error {
		rows, err := conn.QueryContext(ctx, `SELECT id, name, qualified_name, COALESCE(content,'') FROM code_elements`)
		if err != nil {
			return fmt.Errorf("store: fts backfill read: %w", err)
		}
		type row struct {
			id int64
			e  Element
		}
		var all []row
		for rows.Next() {
			var r row
			if err := rows.Scan(&r.id, &r.e.Name, &r.e.QualifiedName, &r.e.Content); err != nil {
				rows.Close()
				return err
			}
			all = append(all, r)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, r := range all {
			if _, err := conn.ExecContext(ctx, `DELETE FROM elements_fts WHERE rowid = ?`, r.id); err != nil {
				return fmt.Errorf("store: fts backfill delete: %w", err)
			}
			if _, err := conn.ExecContext(ctx, `INSERT INTO elements_fts (rowid, name, qualified_name, content) VALUES (?, ?, ?, ?)`,
				r.id, r.e.Name, r.e.QualifiedName, ftsContent(r.e)); err != nil {
				return fmt.Errorf("store: fts backfill insert: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	return s.KVSet(ctx, "fts", "terms_version", ftsTermsVersion)
}

// MigrationStep is one embedded schema migration, identified by its
// ordinal version and name.
type MigrationStep struct {
	Version int
	Name    string
}

// Migrations returns the embedded migration list (version + name, oldest
// first) as a read-only view. Doctor --deep and other tooling compare it
// against the applied schema_migrations ledger for drift, without any
// write access to the store.
func Migrations() []MigrationStep {
	out := make([]MigrationStep, 0, len(migrations))
	for _, m := range migrations {
		out = append(out, MigrationStep{Version: m.version, Name: m.name})
	}
	return out
}

// AppliedMigrations returns the versions recorded in the store's
// schema_migrations ledger, ascending. It is the read side of Migrate for
// tooling that reports the applied/pending split (the `leankg migrate` verb);
// doctor --deep reads the same table through its own probes. A store that was
// never migrated fails with the driver's "no such table" error.
func (s *Store) AppliedMigrations(ctx context.Context) ([]int, error) {
	rows, err := s.db.QueryContext(ctx, appliedMigrationsQuery)
	if err != nil {
		return nil, fmt.Errorf("store: applied migrations: %w", err)
	}
	defer rows.Close()
	return collectVersions(rows)
}

// appliedMigrationsQuery reads the ledger both engines share.
const appliedMigrationsQuery = `SELECT version FROM schema_migrations ORDER BY version`

// collectVersions drains a version column; the caller owns closing rows.
func collectVersions(rows scanRows) ([]int, error) {
	var out []int
	for rows.Next() {
		var v int
		if err := rows.Scan(&v); err != nil {
			return nil, fmt.Errorf("store: applied migrations: %w", err)
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: applied migrations: %w", err)
	}
	return out, nil
}
