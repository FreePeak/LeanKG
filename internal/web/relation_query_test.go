package web

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/core"
	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/store"
)

// A relation question on the NL endpoint answers with the callers query gives:
// neither callees nor neighbours of neighbours.
func TestQueryGraphAnswersWhoCallsWithTheCallers(t *testing.T) {
	srv, _ := newServer(t)
	res, err := http.Post(srv.URL+"/api/query-graph", "application/json", bytes.NewBufferString(`{"question":"who calls login?"}`))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var body struct {
		Data struct {
			Nodes []struct {
				QN string `json:"qualified_name"`
			} `json:"nodes"`
		} `json:"data"`
	}
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, n := range body.Data.Nodes {
		got = append(got, n.QN)
	}
	slices.Sort(got)
	if want := []string{"src/auth.rs::authenticate", "src/auth.rs::login"}; !slices.Equal(got, want) {
		t.Fatalf("nodes = %v, want %v (the seed and its one caller)", got, want)
	}
}

// Files that were not read are said where the guidance is.
func TestQueryGraphSaysWhichFilesWereNotRead(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	files := map[string]string{"lib/pot.ts": "export class Pot {\n  pour() {}\n}\n"}
	// More files spell the name than one question reads and lists by line: it
	// reads 100 and lists up to 100 more.
	for i := range 220 {
		files[fmt.Sprintf("far/f%03d.ts", i)] = "export function f(x: any) {\n  x.pour()\n}\n"
	}
	for name, content := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	st, err := store.OpenBackend(ctx, store.OpenOptions{DBPath: filepath.Join(t.TempDir(), "leankg.db"), Mode: store.RW})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := index.IndexDir(ctx, st, dir); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(APIHandler(core.New(st, core.Options{ProjectDir: dir}), nil))
	t.Cleanup(srv.Close)

	var body struct {
		Data struct {
			Relation struct {
				Guidance string `json:"guidance"`
			} `json:"relation"`
		} `json:"data"`
	}
	postJSON(t, srv.URL+"/api/query-graph", `{"question":"who calls lib/pot.ts::Pot.pour?"}`, &body)
	got := body.Data.Relation.Guidance
	// The unread line comes beside the note on the possible sites.
	for _, want := range []string{"pour also in up to", "not read", "possible"} {
		if !strings.Contains(got, want) {
			t.Errorf("want %q in guidance %q", want, got)
		}
	}
}
