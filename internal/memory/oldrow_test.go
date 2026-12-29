package memory

import (
	"context"
	"testing"
)

// An older release that still runs writes rows with no doc and an unfolded body
// into the current index; search must match them and show their line.
func TestSearchReadsRowsOfAnOlderWriter(t *testing.T) {
	ctx := context.Background()
	m, err := Open(ctx, t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	for _, line := range []string{"giraffe two", "đường ray"} {
		if _, err := m.fts.ExecContext(ctx, `INSERT INTO memory_fts(kind, path, bank, entry_id, doc, body) VALUES ('file', 'topics/b.md', '', '', '', ?)`, line); err != nil {
			t.Fatal(err)
		}
	}
	for query, want := range map[string]string{"giraffe": "giraffe two", "đường": "đường ray"} {
		hits, err := m.Search(ctx, query, 5)
		if err != nil || len(hits) != 1 || hits[0].Snippet != want {
			t.Errorf("Search(%q) = %+v, %v; want snippet %q", query, hits, err, want)
		}
	}
}
