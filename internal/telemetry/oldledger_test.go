package telemetry

import (
	"context"
	"database/sql"
	"fmt"
	"maps"
	"path/filepath"
	"strings"
	"testing"
	"time"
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

// A ledger from before the answer mark opens read only and read write; its rows
// read as unrecorded. A program from before the mark names its columns, so it
// still writes to a newer ledger, and its rows read the same way.
func TestAnswerMarkOnOldAndNewLedgers(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "old.db")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	old := schemaMigrations[:len(schemaMigrations)-1]
	queries := []string{`CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY, applied_at INTEGER NOT NULL)`}
	queries = append(queries, old...)
	for i := range old {
		queries = append(queries, fmt.Sprintf(`INSERT INTO schema_migrations VALUES (%d, 0)`, i+1))
	}
	oldInsert := `INSERT INTO calls (id, ts, latency_ms, transport, method) VALUES (?, ?, 0, 'stdio', 'tools/call')`
	queries = append(queries, strings.Replace(oldInsert, "?, ?", "'a', 1", 1))
	for _, q := range queries {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	db.Close()
	marks := func(readOnly bool, want map[string]string) {
		t.Helper()
		st, err := OpenSQLite(ctx, path, readOnly)
		if err != nil {
			t.Fatalf("readOnly=%v: %v", readOnly, err)
		}
		defer st.Close()
		calls, err := st.Calls(ctx, CallFilter{})
		if err != nil {
			t.Fatalf("readOnly=%v: %v", readOnly, err)
		}
		got := map[string]string{}
		for _, c := range calls {
			got[c.ID] = c.AnswerMark
		}
		if !maps.Equal(got, want) {
			t.Fatalf("readOnly=%v: marks %v, want %v", readOnly, got, want)
		}
	}
	marks(true, map[string]string{"a": MarkUnrecorded})
	marks(false, map[string]string{"a": MarkUnrecorded})
	st, err := OpenSQLite(ctx, path, false)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := st.InsertCalls(ctx, []CallEvent{{ID: "b", TS: now, AnswerMark: MarkComplete}, {ID: "c", TS: now}}); err != nil {
		t.Fatal(err)
	}
	st.Close()
	if db, err = sql.Open("sqlite", "file:"+path); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(oldInsert, "d", now.UnixNano()); err != nil {
		t.Fatal(err)
	}
	db.Close()
	marks(true, map[string]string{"a": MarkUnrecorded, "b": MarkComplete, "c": "", "d": MarkUnrecorded})
}

// Only the fixed words reach a ledger row.
func TestNoteMarkKeepsOnlyTheFixedWords(t *testing.T) {
	ctx, mark := WithMarkSlot(context.Background())
	for _, word := range []string{"ParseOrder", "", MarkUnrecorded} {
		NoteMark(ctx, word)
		if got := mark(); got != "" {
			t.Fatalf("NoteMark(%q) kept %q", word, got)
		}
	}
	for _, word := range []string{MarkComplete, MarkPartial, MarkNotVerified} {
		if NoteMark(ctx, word); mark() != word {
			t.Fatalf("NoteMark(%q) kept %q", word, mark())
		}
	}
}
