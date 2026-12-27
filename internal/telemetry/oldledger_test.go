package telemetry

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
)

// A ledger written before "not scored" was recorded opens read only and read
// write. Its 0 meant not scored.
func TestOldLedgerStillOpens(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "old.db")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY, applied_at INTEGER NOT NULL)`,
		schemaMigrations[0], schemaMigrations[1],
		`INSERT INTO schema_migrations VALUES (1, 0), (2, 0)`,
		`INSERT INTO ab_runs (id, judge_score, imported_at) VALUES ('a', 0, 1), ('b', 3, 2)`,
		`INSERT INTO ab_rules (group_name, token_change, target, met, imported_at) VALUES ('g', -1, -2, 0, 1)`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	for _, readOnly := range []bool{true, false} {
		st, err := OpenSQLite(ctx, path, readOnly)
		if err != nil {
			t.Fatalf("readOnly=%v: %v", readOnly, err)
		}
		runs, err := st.ABRuns(ctx)
		if err != nil || len(runs) != 2 || runs[0].JudgeScore != nil || runs[1].JudgeScore == nil || *runs[1].JudgeScore != 3 {
			t.Fatalf("readOnly=%v: runs=%+v err=%v", readOnly, runs, err)
		}
		rules, err := st.ABRules(ctx)
		if err != nil || len(rules) != 1 || rules[0].Group != "g" {
			t.Fatalf("readOnly=%v: rules=%+v err=%v", readOnly, rules, err)
		}
		st.Close()
	}
}
