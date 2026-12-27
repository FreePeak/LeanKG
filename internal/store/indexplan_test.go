package store

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

// The statements an index run repeats per file or per changed name must find
// their rows by key. A plan that only fixes project_id reads the whole project
// each time, which made indexing quadratic in the size of the store.
func TestIndexStatementsDoNotReadTheWholeProject(t *testing.T) {
	ctx := context.Background()
	st, err := openSQLite(ctx, filepath.Join(t.TempDir(), "s.db"), RW)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	among, amongArgs, err := orphanEdgeAmongWhere("p", []string{"a"}, []string{"calls", "imports"})
	if err != nil {
		t.Fatal(err)
	}
	for name, q := range map[string]struct {
		sql  string
		args []any
	}{
		"edges of a file":       {deleteFileEdgesSQL, []any{"p", "f", "p", "f"}},
		"elements of a name":    {goElementsNamedSQL, []any{"n", "n", "p"}},
		"orphans of some names": {"DELETE FROM relationships WHERE " + among, amongArgs},
	} {
		t.Run(name, func(t *testing.T) {
			rows, err := st.db.QueryContext(ctx, "EXPLAIN QUERY PLAN "+q.sql, q.args...)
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
			for _, d := range plan {
				if strings.HasSuffix(d, "(project_id=?)") || strings.HasPrefix(d, "SCAN relationships") || strings.HasPrefix(d, "SCAN code_") {
					t.Errorf("reads the whole project: %s\nplan:\n%s", d, strings.Join(plan, "\n"))
				}
			}
		})
	}
}
