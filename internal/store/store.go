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
	"errors"
	"fmt"
	"os"
	"strconv"
	"sync"
	"sync/atomic"

	"github.com/FreePeak/LeanKG/internal/errs"
	"github.com/FreePeak/LeanKG/internal/leankghome"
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
	stmts   sync.Map     // query -> *sql.Stmt, see read
	decoded decodedEdges // the edge blobs read
	noted   atomic.Int64 // new (target, prefix) pairs since the last fold
	used    atomic.Int64 // and bytes of uses
	gitText gitText      // the text read from git, not the store
	db      *sql.DB
	mode    Mode
	path    string
	project string
}

// Project returns the tenant key this handle reads and writes.
func (s *Store) Project() string { return s.project }

// sqliteDriver is the database/sql driver every store opens with. The query
// plan test swaps in one that records each statement.
var sqliteDriver = "sqlite"

// openSQLite opens the store at path for the standalone tenant. It is the
// direct-open entry tests and tools use when no project directory is involved.
func openSQLite(ctx context.Context, path string, mode Mode) (*Store, error) {
	return openSQLiteProject(ctx, path, mode, StandaloneProjectID)
}

// missingStore is the refusal to read a store that does not exist: the coded
// error a caller reads, which still is os.ErrNotExist to errors.Is.
type missingStore struct{ coded *errs.Error }

func (e missingStore) Error() string { return e.coded.Error() }

func (e missingStore) Unwrap() []error { return []error{e.coded, os.ErrNotExist} }

// ErrOlderLayout is the read-only refusal of a store only a writer can rebuild.
var ErrOlderLayout = errors.New("has the layout of an older leankg")

// openSQLiteProject opens (creating if needed in RW mode) the store at path
// for one project. project is the tenant key (ProjectID) every row of
// project-owned data is scoped to.
func openSQLiteProject(ctx context.Context, path string, mode Mode, project string) (*Store, error) {
	if mode == RO {
		if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
			return nil, missingStore{coded: errs.NewError(errs.ProjectNotInitialized, "there is no index store at "+path+": nothing has been indexed there",
				"run `leankg index <dir>` on the project, or point LEANKG_DB_PATH at the store you meant")}
		} else if err != nil {
			return nil, fmt.Errorf("store: read-only open of %s: %w", path, err)
		}
	} else if err := leankghome.PrepareDatabase(path); err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}

	dsn := "file:" + path + "?_pragma=busy_timeout(" + strconv.FormatInt(leankghome.BusyTimeout.Milliseconds(), 10) + ")"
	// Names, rows and texts sit in tables of their own: 8 MB of page cache,
	// not the default 2, keeps a walk and a first index from reading the same
	// pages again and again.
	dsn += "&_pragma=cache_size(-8000)"
	newFile := false
	if mode == RO {
		dsn += "&_pragma=query_only(ON)"
	} else {
		// An EXISTING store keeps its page size: SQLite adopts a new one
		// only while a VACUUM rewrites the file, and that rewrite is the
		// operator's call (UpgradePageSize), never this package's.
		newFile = newStoreFile(path)
		dsn += "&_pragma=foreign_keys(ON)&_pragma=synchronous(NORMAL)"
		// A transaction takes the write lock when it begins, where
		// busy_timeout applies. A deferred one that reads before it writes
		// fails with SQLITE_BUSY at once when another process committed in
		// between, which two projects indexing into the shared store do.
		dsn += "&_txlock=immediate"
	}
	db, err := sql.Open(sqliteDriver, dsn)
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
		// which is why journal_mode is not in the DSN (the driver's pragmas
		// run at connect, before this code can set the page size on an empty
		// file).
		if _, err := db.ExecContext(ctx, "PRAGMA page_size = "+strconv.Itoa(DefaultPageSize)); err != nil {
			db.Close()
			return nil, fmt.Errorf("store: set page size: %w", err)
		}
	}
	if mode == RW {
		if err := leankghome.EnableWAL(ctx, db); err != nil {
			db.Close()
			return nil, fmt.Errorf("store: %w", err)
		}
	}
	s := &Store{db: db, mode: mode, path: path, project: project}
	if mode == RO {
		if err := s.refuseUnreadable(ctx); err != nil {
			db.Close()
			return nil, err
		}
	}
	return s, nil
}

// refuseUnreadable is why a read-only open cannot serve the store: it has the
// older layout, which only a writer can rebuild and no query reads, or a run
// was ended before it made the tables. A recorded reason is part of the answer.
func (s *Store) refuseUnreadable(ctx context.Context) error {
	var tables, old int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*), COUNT(CASE WHEN name IN ('code_elements', 'edge') THEN 1 END)
		FROM sqlite_master WHERE type = 'table' AND name != 'schema_migrations'`).Scan(&tables, &old); err != nil {
		return nil // the first read of the caller reports it
	}
	why := StoppedReason(s)
	var err error
	switch {
	case tables == 0 && why != "":
		err = missingStore{coded: errs.NewError(errs.ProjectNotInitialized, "the index store at "+s.path+" has no tables yet: nothing has been indexed there",
			"run `leankg index <dir>` on the project")}
	case old > 0:
		err = fmt.Errorf("store: %s %w: run `leankg index <dir>` on a repository to rebuild it", s.path, ErrOlderLayout)
	default:
		return nil
	}
	if why != "" {
		err = fmt.Errorf("%w; the last index run did not finish (%s)", err, why)
	}
	return err
}

// Close closes the underlying database and the git process, if one started.
func (s *Store) Close() error {
	s.gitText.close()
	return s.db.Close()
}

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
// order and recorded in schema_migrations; each runs inside one transaction.
//
// Every step reads without a lock whether it has anything to do, so a start
// with nothing pending never waits for another process's write. A step with
// work to do reads that again inside its transaction, which holds the write
// lock from BEGIN (the DSN's _txlock=immediate): a process that waited for
// another one to do the work finds it done.
func (s *Store) Migrate(ctx context.Context) error {
	if err := migrateModeError(s.mode); err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, schemaMigrationsDDL); err != nil {
		return fmt.Errorf("store: ensure schema_migrations: %w", err)
	}
	// A new store is made in one transaction: a run ended on the way leaves no
	// tables, not part of them, which would read as an older layout.
	var recorded int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations`).Scan(&recorded); err != nil {
		return fmt.Errorf("store: read schema_migrations: %w", err)
	}
	if recorded == 0 {
		if err := s.applyMigration(ctx, migrations...); err != nil {
			return err
		}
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
		var seeded int
		if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM write_watermark WHERE project_id = ?`, s.project).Scan(&seeded); err != nil {
			return fmt.Errorf("store: probe watermark: %w", err)
		}
		// An INSERT that ignores its conflict still takes the write lock.
		if seeded == 0 {
			if _, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO write_watermark (project_id, seq, at) VALUES (?, 0, 0)`, s.project); err != nil {
				return fmt.Errorf("store: seed watermark: %w", err)
			}
		}
	}
	if err := s.backfillFTSTerms(ctx); err != nil {
		return err
	}
	return s.reclaimUpgrade(ctx)
}

// migrationConn is what a Migrate step runs its statements on: the store
// itself, or the transaction that holds the write lock. *sql.DB and *sql.Tx
// satisfy it.
type migrationConn interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// migrationApplied reports whether the ledger records version.
func migrationApplied(ctx context.Context, q migrationConn, version int) (bool, error) {
	var n int
	err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations WHERE version = ?`, version).Scan(&n)
	return n == 1, err
}

// applyMigration applies those of ms the ledger does not record, in one
// transaction: the migrations and their ledger rows commit or roll back
// together.
func (s *Store) applyMigration(ctx context.Context, ms ...migration) error {
	pending := false
	for _, m := range ms {
		done, err := migrationApplied(ctx, s.db, m.version)
		if err != nil {
			return err
		}
		pending = pending || !done
	}
	if !pending {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, m := range ms {
		if err := migrateIn(ctx, tx, m); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit migrations: %w", err)
	}
	return nil
}

// migrateIn applies m and records it, unless it is recorded.
func migrateIn(ctx context.Context, tx migrationConn, m migration) error {
	if done, err := migrationApplied(ctx, tx, m.version); err != nil || done {
		return err
	}
	var err error
	if apply := migrationAppliers[m.version]; apply != nil {
		err = apply(ctx, tx)
	} else {
		_, err = tx.ExecContext(ctx, m.ddl)
	}
	if err != nil {
		return fmt.Errorf("store: migration %03d %s: %w", m.version, m.name, err)
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO schema_migrations (version, name, applied_at) VALUES (?, ?, strftime('%Y-%m-%dT%H:%M:%fZ','now'))`, m.version, m.name)
	if err != nil {
		return fmt.Errorf("store: record migration %03d: %w", m.version, err)
	}
	return nil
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
	if tables, err := s.adoptableTables(ctx, s.db); err != nil || len(tables) == 0 {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	tables, err := s.adoptableTables(ctx, tx)
	if err != nil {
		return err
	}
	for _, table := range tables {
		if _, err := tx.ExecContext(ctx, `UPDATE `+table+` SET project_id = ? WHERE project_id = ''`, s.project); err != nil {
			return fmt.Errorf("store: adopt legacy rows in %s: %w", table, err)
		}
	}
	return tx.Commit()
}

// adoptableTables returns the tables whose legacy rows belong to this project:
// none when another project already owns rows in one of them.
func (s *Store) adoptableTables(ctx context.Context, q migrationConn) ([]string, error) {
	tables, err := legacyTables(ctx, q)
	if err != nil || len(tables) == 0 {
		return nil, err
	}
	owned, err := s.hasOtherProjectRows(ctx, q, tables)
	if err != nil || owned {
		return nil, err
	}
	return tables, nil
}

// legacyScopedTables are the tables that carried project-owned rows before
// project_id existed (migration 21 added it).
var legacyScopedTables = []string{
	"graph_project", "code_files", "emb_stamp",
	"embedding_state", "embedding_vectors", "embed_runs", "context_metrics",
	"file_summaries", "knowledge_entries", "incidents", "service_metadata",
	"env_snapshots", "kv", "write_watermark",
}

// legacyTables returns the scoped tables that hold at least one row with an
// empty project_id. A table that does not exist in this store (a partial
// synthetic schema) is skipped, never an error.
func legacyTables(ctx context.Context, q migrationConn) ([]string, error) {
	var out []string
	for _, table := range legacyScopedTables {
		var n int
		err := q.QueryRowContext(ctx, `SELECT 1 FROM `+table+` WHERE project_id = '' LIMIT 1`).Scan(&n)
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

func (s *Store) hasOtherProjectRows(ctx context.Context, q migrationConn, tables []string) (bool, error) {
	for _, table := range tables {
		var n int
		err := q.QueryRowContext(ctx, `SELECT 1 FROM `+table+` WHERE project_id NOT IN ('', ?) LIMIT 1`, s.project).Scan(&n)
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
// ftsContent once per store and ftsTermsVersion (RS-13: identifier-split names). Rows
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
	if done, err := ftsTermsCurrent(ctx, s.db); err != nil || done {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if done, err := ftsTermsCurrent(ctx, tx); err != nil || done {
		return err
	}
	if err := reindexFTS(ctx, tx); err != nil {
		return err
	}
	if err := s.kvPut(ctx, tx, "fts", "terms_version", ftsTermsVersion); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	return s.BumpWatermark(ctx)
}

// ftsTermsCurrent reports whether the keyword rows are of this version. The
// marker is kept under the project whose run rewrote them, and a rewrite covers
// every project of the store, so the marker of any project answers.
func ftsTermsCurrent(ctx context.Context, q migrationConn) (bool, error) {
	var done bool
	err := q.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM kv WHERE key = 'fts' || char(31) || 'terms_version' AND value = ?)`,
		ftsTermsVersion).Scan(&done)
	return done, err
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
