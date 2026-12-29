package memory

import (
	"context"
	"testing"
)

// Vietnamese typed without đ, or in decomposed Unicode, finds the stored text,
// and the text comes back as it was written.
func TestRecallFoldsDStrokeAndNFD(t *testing.T) {
	ctx := context.Background()
	m, err := Open(ctx, t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Close() })
	const body = "Địa chỉ giao đơn hàng ban đêm"
	if err := m.RetainRaw(ctx, "cc-global", []Entry{{ID: "vn", Content: body}}); err != nil {
		t.Fatal(err)
	}
	if err := m.Create(ctx, "topics/vn.md", body+"\n"); err != nil {
		t.Fatal(err)
	}
	// The escaped forms are decomposed (NFD): a base letter and a combining mark.
	queries := []string{"dia", "don", "dem", "địa", "Đơn",
		"de\u0302m", "đe\u0302m", "đi\u0323a", "ha\u0300ng"}
	check := func(t *testing.T) {
		for _, q := range queries {
			rows, err := m.Recall(ctx, "cc-global", q, 5)
			if err != nil || len(rows) != 1 || rows[0].Content != body {
				t.Errorf("Recall(%q) = %+v, %v", q, rows, err)
			}
			hits, err := m.Search(ctx, q, 5)
			if err != nil || len(hits) != 1 || hits[0].Snippet != body {
				t.Errorf("Search(%q) = %+v, %v", q, hits, err)
			}
		}
	}
	check(t)

	// An index built by the previous version is rebuilt on open.
	if _, err := m.fts.Exec(`UPDATE memory_fts SET body = ?, doc = CASE WHEN kind = 'file' THEN '' ELSE doc END`, body); err != nil {
		t.Fatal(err)
	}
	if _, err := m.fts.Exec(`UPDATE memory_meta SET value = '3' WHERE key = 'index_version'`); err != nil {
		t.Fatal(err)
	}
	if err := m.ensureIndex(ctx); err != nil {
		t.Fatal(err)
	}
	check(t)
}
