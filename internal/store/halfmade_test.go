package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A run ended while it makes a new store leaves no tables, never part of them:
// part of them reads as the layout of an older leankg.
func TestANewStoreIsMadeWholeOrNotAtAll(t *testing.T) {
	ctx := context.Background()
	all := migrations
	t.Cleanup(func() { migrations = all })
	migrations = append(all[:len(all):len(all)], migration{version: 1 << 20, name: "ends-the-run", ddl: "not sql"})
	st, err := openSQLiteProject(ctx, filepath.Join(t.TempDir(), "s.db"), RW, "p")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.Migrate(ctx); err == nil {
		t.Fatal("the last migration did not fail")
	}
	var tables int
	if err := st.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name != 'schema_migrations'`).Scan(&tables); err != nil || tables != 0 {
		t.Errorf("tables left: %d %v", tables, err)
	}
}

// Every state a store can be left in by a run that was ended: a reader is
// refused with the reason or can read the reason, and the next writer repairs
// it. 0 migrations is an empty file.
func TestAStoreLeftByAStoppedRunSaysWhyAndIsRepaired(t *testing.T) {
	ctx := context.Background()
	for k := range len(migrations) + 1 {
		o := OpenOptions{ProjectDir: t.TempDir(), DBPath: filepath.Join(t.TempDir(), "s.db"), Mode: RW}
		StopNoterAt(o)("why-it-stopped")
		if k > 0 {
			st, err := openSQLiteProject(ctx, o.DBPath, RW, ProjectID(o.ProjectDir))
			if err != nil {
				t.Fatal(err)
			}
			_, err = st.db.ExecContext(ctx, schemaMigrationsDDL)
			for _, m := range migrations[:k] {
				err = errors.Join(err, st.applyMigration(ctx, m))
			}
			if err := errors.Join(err, st.Close()); err != nil {
				t.Fatal(err)
			}
		}
		read := o
		read.Mode = RO
		if st, err := OpenBackend(ctx, read); err != nil {
			if !strings.Contains(err.Error(), "why-it-stopped") {
				t.Errorf("%d migrations: the refusal gives no reason: %v", k, err)
			}
			if k == 0 && errors.Is(err, ErrOlderLayout) {
				t.Errorf("an empty store is called older: %v", err)
			}
		} else {
			if _, err := st.ElementCount(ctx); err != nil || StoppedReason(st) != "why-it-stopped" {
				t.Errorf("%d migrations: opened, count %v, reason %q", k, err, StoppedReason(st))
			}
			st.Close()
		}
		st, err := OpenBackend(ctx, o)
		if err != nil {
			t.Fatal(err)
		}
		if err := errors.Join(st.Migrate(ctx), st.Close()); err != nil {
			t.Fatalf("%d migrations: not repaired: %v", k, err)
		}
		if st, err = OpenBackend(ctx, read); err != nil {
			t.Errorf("%d migrations: refused after the repair: %v", k, err)
		} else {
			st.Close()
		}
	}
}

// A run killed outright while it makes a new store leaves no table and no
// reason: a reader is still told to index, not that a table is missing.
func TestAStoreWithoutTablesIsRefusedReadOnly(t *testing.T) {
	ctx := context.Background()
	for _, ddl := range []string{"", schemaMigrationsDDL} {
		path := filepath.Join(t.TempDir(), "s.db")
		st, err := openSQLiteProject(ctx, path, RW, "p")
		if err != nil {
			t.Fatal(err)
		}
		_, err = st.db.ExecContext(ctx, ddl)
		if err := errors.Join(err, st.Close()); err != nil {
			t.Fatal(err)
		}
		ro, err := openSQLiteProject(ctx, path, RO, "p")
		if err == nil {
			ro.Close()
			t.Fatalf("ledger %v: opened", ddl != "")
		}
		if !errors.Is(err, os.ErrNotExist) || !strings.Contains(err.Error(), "has no tables yet") || !strings.Contains(err.Error(), "leankg index <dir>") {
			t.Errorf("ledger %v: %v", ddl != "", err)
		}
	}
}
