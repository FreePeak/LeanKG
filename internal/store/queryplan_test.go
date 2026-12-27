package store_test

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/core"
	"github.com/FreePeak/LeanKG/internal/langs"
	"github.com/FreePeak/LeanKG/internal/store"
)

var planFixture = map[string]string{
	"go.mod": "module fixture\n\ngo 1.22\n",
	"pkg/a.go": `package pkg

type Reader interface{ Read() int }

type File struct{}

func (File) Read() int { return 1 }

func Use(r Reader) int { return r.Read() + helper() }

func helper() int { return 2 }
`,
	"pkg/b.go": `package pkg

func Run() int {
	f := File{}
	return Use(f) + f.Read()
}
`,
}

// wholeTable is a plan line that reads a whole table, or every row of a
// project: a scan, or a search whose only constraint is project_id.
var wholeTable = regexp.MustCompile(`^SCAN (ce|code_elements|relationships|r)( |$)|(idx_code_elements|idx_relationships|autoindex_code_elements|autoindex_relationships)\w* \(project_id=\?\)$`)

// readsMany are the statements that have to look at every row: a substring
// match on names, the near-miss search of an unknown symbol, the element count
// that weighs the words of a ranked query, and the seeks that stop at one row.
var readsMany = []string{
	" LIKE ?",
	"SELECT name, qualified_name FROM code_elements WHERE project_id = ?",
	"SELECT COUNT(*) FROM code_elements WHERE project_id = ?",
	"SELECT EXISTS(SELECT 1 FROM code_elements WHERE project_id = ? LIMIT 1)",
}

// No statement of a query may read every element or edge: a store holds
// hundreds of thousands of them.
func TestQueryStatementsUseAnIndex(t *testing.T) {
	ctx := context.Background()
	db := filepath.Join(t.TempDir(), "leankg.db")
	var dirs []string
	for range 2 { // two projects with the same names share the store
		dir := t.TempDir()
		for name, src := range planFixture {
			p := filepath.Join(dir, name)
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		rw, err := store.OpenBackend(ctx, store.OpenOptions{ProjectDir: dir, DBPath: db, Mode: store.RW})
		if err != nil {
			t.Fatal(err)
		}
		if err := rw.Migrate(ctx); err != nil {
			t.Fatal(err)
		}
		e := core.New(rw, core.Options{ProjectDir: dir})
		reg := langs.DefaultRegistry()
		if _, err := reg.Activate(ctx, dir); err != nil {
			t.Fatal(err)
		}
		if _, err := e.IndexDir(ctx, dir, reg); err != nil {
			t.Fatal(err)
		}
		e.Close()
		if err := rw.Close(); err != nil {
			t.Fatal(err)
		}
		dirs = append(dirs, dir)
	}

	statements, stop := store.TraceStatements()
	defer stop()
	st, err := store.OpenBackend(ctx, store.OpenOptions{ProjectDir: dirs[0], DBPath: db, Mode: store.RO})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	e := core.New(st, core.Options{ProjectDir: dirs[0]})
	defer e.Close()

	for _, q := range []struct {
		verb, symbol string
		depth        int
	}{
		{"callers", "helper", 3}, {"callers", "Reader", 1}, {"callers", "pkg/a.go::File.Read", 1},
		{"callers", "NoSuchName", 1}, {"callees", "Use", 1}, {"impact", "helper", 3}, {"impact", "pkg/a.go", 3},
	} {
		if _, err := e.Relations(ctx, q.verb, q.symbol, q.depth, 0, ""); err != nil && q.symbol != "NoSuchName" {
			t.Fatalf("%s %s: %v", q.verb, q.symbol, err)
		}
	}
	for _, q := range []core.QueryRequest{
		{Query: "helper"}, {Query: "how does the file read"}, {Query: "NoSuchName"},
		{Action: "exact", Query: "helper"}, {Action: "fuzzy", Query: "read file"},
		{Action: "semantic", Query: "read the fileReader"}, {Action: "callers", Query: "helper"},
		{Action: "callees", Query: "Use"}, {Action: "impact", Query: "helper"},
		{Action: "impact", Query: "pkg/a.go"}, {Action: "path", Query: "Run", Args: map[string]any{"to": "helper"}},
		{Action: "context", Query: "helper"}, {Action: "explain", Query: "helper"},
		{Action: "callers", Query: "NoSuchName"},
	} {
		if _, err := e.Query(ctx, q); err != nil {
			t.Fatalf("query %s %q: %v", q.Action, q.Query, err)
		}
	}
	// The other project holds the same names: none of them may answer here.
	for _, name := range []string{"helper", "pkg/a.go::File.Read"} {
		if els, err := st.FindExact(ctx, name); err != nil || len(els) != 1 {
			t.Fatalf("FindExact %s = %d elements, %v; want the one of this project", name, len(els), err)
		}
	}
	for _, q := range []string{"helper", "pkg/a.go"} {
		if _, _, err := e.ImpactHits(ctx, q, 3); err != nil {
			t.Fatalf("impact hits %s: %v", q, err)
		}
	}
	if _, _, err := st.Hybrid(ctx, store.HybridQuery{Text: "read the file", Limit: 10}); err != nil {
		t.Fatal(err)
	}
	run := statements()
	// status counts the whole project by nature, so it runs after the record.
	if _, err := e.Status(ctx); err != nil {
		t.Fatal(err)
	}

	plain, err := sql.Open("sqlite", "file:"+db+"?_pragma=query_only(ON)")
	if err != nil {
		t.Fatal(err)
	}
	defer plain.Close()
	for _, s := range run {
		if slices.ContainsFunc(readsMany, func(part string) bool { return strings.Contains(s.SQL, part) }) {
			continue
		}
		rows, err := plain.QueryContext(ctx, "EXPLAIN QUERY PLAN "+s.SQL, s.Args...)
		if err != nil {
			t.Fatalf("explain %s: %v", s.SQL, err)
		}
		for rows.Next() {
			var id, parent, unused int
			var detail string
			if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
				t.Fatal(err)
			}
			if wholeTable.MatchString(detail) {
				t.Errorf("%s\n  in: %s", detail, strings.Join(strings.Fields(s.SQL), " "))
			}
		}
		if err := rows.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
