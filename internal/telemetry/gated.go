package telemetry

// The ledger remembers which LeanKG stores were seen with accounts on. The
// usage data of a home stays closed to anonymous callers while one of them has
// accounts on or cannot be read; a store the ledger never saw that way closes
// nothing. The rows are not history: a purge keeps them.

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"time"
)

// gatedScanKey marks, in meta, a ledger whose projects were not yet checked
// for stores with accounts on. The migration that adds gated_stores sets it.
const gatedScanKey = "gated_scan"

// GatedStore is a store file that was seen with accounts on.
type GatedStore struct {
	Path      string    `json:"path"`
	FirstSeen time.Time `json:"first_seen"`
}

// OpenExisting opens the ledger of home for writing, never creating it: a home
// without one gives an error wrapping os.ErrNotExist.
func OpenExisting(ctx context.Context, home string) (*SQLiteStore, error) {
	return openLedger(ctx, DBPath(home))
}

// RememberGated records that the store at path was seen with accounts on. A
// remembered store keeps the time it was first seen.
func (s *SQLiteStore) RememberGated(ctx context.Context, path string) error {
	return s.remember(ctx, GatedStore{Path: path, FirstSeen: time.Now()})
}

func (s *SQLiteStore) remember(ctx context.Context, g GatedStore) error {
	_, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO gated_stores(path, first_seen) VALUES (?, ?)`, g.Path, toNanos(g.FirstSeen))
	if err != nil {
		return fmt.Errorf("telemetry: remember a store with accounts: %w", err)
	}
	return nil
}

// ForgetGated drops path from the remembered stores.
func (s *SQLiteStore) ForgetGated(ctx context.Context, path string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM gated_stores WHERE path = ?`, path); err != nil {
		return fmt.Errorf("telemetry: forget a store with accounts: %w", err)
	}
	return nil
}

// GatedStores lists the remembered stores by path.
func (s *SQLiteStore) GatedStores(ctx context.Context) ([]GatedStore, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT path, first_seen FROM gated_stores ORDER BY path`)
	if err != nil {
		return nil, fmt.Errorf("telemetry: stores with accounts: %w", err)
	}
	defer rows.Close()
	var out []GatedStore
	for rows.Next() {
		var g GatedStore
		var seen int64
		if err := rows.Scan(&g.Path, &seen); err != nil {
			return nil, fmt.Errorf("telemetry: stores with accounts: %w", err)
		}
		g.FirstSeen = fromNanos(seen)
		out = append(out, g)
	}
	return out, rows.Err()
}

// ScanGated completes the gated_stores migration, once per ledger: withAccounts
// is given the directories the ledger already holds rows about and returns
// their stores that have accounts on, which are remembered. It runs to its end
// whatever happens to ctx, or a request that was left would end the scan early.
func (s *SQLiteStore) ScanGated(ctx context.Context, withAccounts func(ctx context.Context, dirs []string) []string) error {
	ctx = context.WithoutCancel(ctx)
	var pending int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM meta WHERE key = ?`, gatedScanKey).Scan(&pending); err != nil {
		return fmt.Errorf("telemetry: stores with accounts: %w", err)
	}
	if pending == 0 {
		return nil
	}
	dirs, err := s.projects(ctx)
	if err != nil {
		return err
	}
	for _, path := range withAccounts(ctx, dirs) {
		if err := s.RememberGated(ctx, path); err != nil {
			return err
		}
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM meta WHERE key = ?`, gatedScanKey); err != nil {
		return fmt.Errorf("telemetry: stores with accounts: %w", err)
	}
	return nil
}

// projects is the distinct directories calls, sessions and memory events name:
// whose data is in the ledger.
func (s *SQLiteStore) projects(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT project FROM calls WHERE project <> ''
		UNION SELECT project FROM sessions WHERE project <> ''
		UNION SELECT cwd FROM memory_events WHERE cwd <> ''`)
	if err != nil {
		return nil, fmt.Errorf("telemetry: projects: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, fmt.Errorf("telemetry: projects: %w", err)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// Delete erases the ledger files of home. The remembered stores move to a new
// ledger, so deleting the history does not open what is recorded next.
func Delete(ctx context.Context, home string) error {
	var keep []GatedStore
	st, err := OpenExisting(ctx, home)
	if err == nil {
		keep, err = st.GatedStores(ctx)
		_ = st.Close()
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Printf("telemetry: the stores with accounts are not kept, the ledger cannot be read: %v", err)
	}
	db := DBPath(home)
	var errs []error
	for _, p := range []string{db, db + "-wal", db + "-shm", db + "-journal"} {
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	if len(keep) == 0 {
		return errors.Join(errs...)
	}
	fresh, err := OpenSQLite(ctx, db, false)
	if err != nil {
		return errors.Join(append(errs, err)...)
	}
	defer fresh.Close()
	for _, g := range keep {
		errs = append(errs, fresh.remember(ctx, g))
	}
	return errors.Join(errs...)
}
