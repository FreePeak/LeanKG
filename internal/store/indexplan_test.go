package store

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

// The statements an index run repeats per file or per changed name must find
// their rows by key. A plan that fixes only the project or the edge type reads
// every row each time, which made indexing quadratic in the size of the store.
func TestIndexStatementsDoNotReadTheWholeProject(t *testing.T) {
	ctx := context.Background()
	st := planStore(t)
	names := symArgs("p", "f::a")
	for name, q := range map[string]struct {
		sql  string
		args []any
	}{
		"names of a file":            {fileSymsSQL, []any{"p", "f"}},
		"one name":                   {symRefSQL, names},
		"the edges of some files":    {blobsSQL, []any{"[1]"}},
		"the names of some ids":      {namesSQL, []any{"[1]"}},
		"the built list of a target": {revSQL, []any{1}},
		"the new pairs of a target":  {revNew, []any{1}},
		"orphans among some names":   {deadNamesSQL, []any{`["a"]`, "p", "p"}},
		"a name in any case":         {findExactSQL, []any{"n", "f", "::a", "p", "n", "n"}},
		"elements of a name":         {goElementsNamedSQL, []any{"n", "n", "p"}},
		"elements of a file":         {fileSpansSQL, []any{"p", "f"}},
		"one element by name":        {"SELECT qualified_name FROM code_elements WHERE id = " + symByNameSQL, names},
	} {
		t.Run(name, func(t *testing.T) {
			plan := explain(ctx, t, st, q.sql, q.args)
			for _, d := range plan {
				scan := strings.HasPrefix(d, "SCAN ") && d != "SCAN CONSTANT ROW" && !strings.Contains(d, "VIRTUAL TABLE")
				whole := strings.HasSuffix(d, "(pj=?)") || strings.HasSuffix(d, "(project_id=?)") && !strings.Contains(d, "graph_project")
				if scan || whole && !strings.Contains(d, " g ") {
					t.Errorf("reads the whole table: %s\nplan:\n%s", d, strings.Join(plan, "\n"))
				}
			}
		})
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
