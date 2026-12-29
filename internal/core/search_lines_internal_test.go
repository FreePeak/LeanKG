package core

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/FreePeak/LeanKG/internal/store"
)

// A changed file or an index behind HEAD may have moved the line, so none is
// given.
func TestNoBodyLineOfAStaleElement(t *testing.T) {
	els := []store.Element{{Name: "notes", LineStart: 1, LineEnd: 2, Content: "# notes\nledger"}}
	rows := []string{"a.md:1 notes | # notes\n"}
	for _, c := range []struct {
		name string
		hit  map[string]any
		resp map[string]any
		want string
	}{
		{"fresh", map[string]any{}, map[string]any{}, "  :2 | ledger\n"},
		{"file changed", map[string]any{"file_changed": true}, map[string]any{}, ""},
		{"index behind", map[string]any{}, map[string]any{"head_sync": store.HeadSyncStale}, ""},
	} {
		got, err := (&Engine{}).rowExtras(context.Background(), QueryRequest{Query: "notes ledger"}, c.resp, []map[string]any{c.hit}, els, rows)
		if err != nil || got[0] != c.want {
			t.Errorf("%s: %q, %v; want %q", c.name, got, err, c.want)
		}
	}
}

// A calls line holds names, so a parent folder's answer puts no repository in
// front of one that a file is called too.
func TestUnderRepoLeavesACallsLine(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "build"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	const line = "  calls: build, run"
	if got := underRepo(line, "svc", dir); got != line {
		t.Errorf("got %q", got)
	}
}
