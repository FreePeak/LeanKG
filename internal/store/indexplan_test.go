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
	among, amongArgs, err := orphanEdgeAmongWhere("p", []string{"a"}, []string{"calls", "imports"})
	if err != nil {
		t.Fatal(err)
	}
	names := symArgs("p", "f::a")
	for name, q := range map[string]struct {
		sql  string
		args []any
	}{
		"edges of a file":             {deleteFileEdgesSQL, append([]any{"p", "f"}, names...)},
		"call edges of a file":        {"DELETE FROM edge WHERE " + fileEdgesWhere(2), []any{"p", "f", "calls", "references"}},
		"reading the edges of a file": {edgeSelectSQL + "src IN (" + fileElementsSQL + ") AND rel_type IN (?)", []any{"p", "d", "imports"}},
		"edges from one element":      {outgoingSQL, names},
		"edges to one element":        {incomingSQL, names},
		"a name in any case":          {findExactSQL, []any{"n", "f", "::a", "p", "n", "n"}},
		"elements of a name":          {goElementsNamedSQL, []any{"n", "n", "p"}},
		"elements of a file":          {"SELECT " + elementCols + " FROM code_elements ce WHERE ce.file = " + fileByPathSQL, []any{"p", "f"}},
		"one element by name":         {"SELECT qualified_name FROM code_elements WHERE id = " + symByNameSQL, names},
		"orphan edges of some names":  {"DELETE FROM edge WHERE " + among, amongArgs},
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
