package store

import (
	"context"
	"slices"
	"testing"
)

// FTS5 writes a column marker for every entry of a column after the first, so
// the column with most of the entries, the text, comes first.
func TestKeywordIndexPutsTheTextFirst(t *testing.T) {
	s := openTestStore(t)
	rows, err := s.db.QueryContext(context.Background(), `SELECT name FROM pragma_table_info('elements_fts')`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var cols []string
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			t.Fatal(err)
		}
		cols = append(cols, c)
	}
	if want := []string{"content", "name", "qualified_name"}; !slices.Equal(cols, want) {
		t.Fatalf("columns = %v, want %v", cols, want)
	}
}
