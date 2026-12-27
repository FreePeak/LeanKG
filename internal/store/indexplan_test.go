package store

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The statements an index run repeats per file or per changed name must find
// their rows by key. A plan that fixes only the project or the edge type reads
// every row each time, which made indexing quadratic in the size of the store.
func TestIndexStatementsDoNotReadTheWholeProject(t *testing.T) {
	ctx := context.Background()
	st := planStore(t)
	among, amongArgs, err := orphanEdgeAmongWhere("p", []string{"a"}, []string{"calls", "imports"})
	if err != nil {
		t.Fatal(err)
	}
	for name, q := range map[string]struct {
		sql  string
		args []any
	}{
		"edges of a file":            {deleteFileEdgesSQL, []any{"p", "f", "p", "f"}},
		"call edges of a file":       {edgeSelectSQL + fileEdgesWhere(2), []any{"p", "calls", "references", "p", "f"}},
		"import edges of a package":  {edgeSelectSQL + fileEdgesWhere(1), []any{"p", "imports", "p", "d"}},
		"edges from one element":     {outgoingSQL, []any{"p", "a"}},
		"elements of a name":         {goElementsNamedSQL, []any{"n", "n", "p"}},
		"orphan edges of some names": {"DELETE FROM relationships WHERE " + among, amongArgs},
	} {
		t.Run(name, func(t *testing.T) {
			plan := explain(ctx, t, st, q.sql, q.args)
			for _, d := range plan {
				whole := strings.HasSuffix(d, "(project_id=?)") || strings.HasPrefix(d, "SCAN relationships") || strings.HasPrefix(d, "SCAN code_")
				if strings.HasPrefix(d, "SEARCH relationships ") {
					whole = !strings.Contains(d, "source_qualified=?") && !strings.Contains(d, "target_qualified=?") && !strings.Contains(d, "(rowid=?)")
				}
				if whole {
					t.Errorf("reads the whole project: %s\nplan:\n%s", d, strings.Join(plan, "\n"))
				}
			}
		})
	}
}

// No statement needs these: each is a prefix of a unique index or, for the edge
// type, picked over a key. A store made before they went loses them.
func TestMigrationDropsIndexesNoStatementNeeds(t *testing.T) {
	ctx := context.Background()
	st := planStore(t)
	for _, ddl := range []string{
		`CREATE INDEX idx_relationships_source ON relationships (project_id, source_qualified)`,
		`CREATE INDEX idx_relationships_type ON relationships (rel_type)`,
		`CREATE INDEX idx_code_elements_project ON code_elements (project_id)`,
		`DELETE FROM schema_migrations WHERE version = 23`,
	} {
		if _, err := st.db.ExecContext(ctx, ddl); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	rows, err := st.db.QueryContext(ctx, `SELECT name FROM sqlite_master WHERE type = 'index' AND tbl_name IN ('relationships', 'code_elements')`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}
		got = append(got, n)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	for _, gone := range []string{"idx_relationships_source", "idx_relationships_type", "idx_code_elements_project"} {
		if slices.Contains(got, gone) {
			t.Errorf("index %s is still there: %v", gone, got)
		}
	}
}

func planStore(t *testing.T) *Store {
	t.Helper()
	st, err := openSQLite(context.Background(), filepath.Join(t.TempDir(), "s.db"), RW)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	return st
}

func explain(ctx context.Context, t *testing.T, st *Store, query string, args []any) []string {
	t.Helper()
	rows, err := st.db.QueryContext(ctx, "EXPLAIN QUERY PLAN "+query, args...)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var plan []string
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		plan = append(plan, detail)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return plan
}
