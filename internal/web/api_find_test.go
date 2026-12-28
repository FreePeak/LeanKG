package web

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"slices"
	"testing"

	"github.com/FreePeak/LeanKG/internal/core"
	"github.com/FreePeak/LeanKG/internal/store"
)

// noFullRead is a store that refuses the read of every element with its source
// text: on a large index that read takes seconds.
type noFullRead struct{ store.Backend }

func (noFullRead) Elements(context.Context) ([]store.Element, error) {
	return nil, errors.New("the whole element table was read")
}

func findServer(t *testing.T) *httptest.Server {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	st, err := store.OpenBackend(ctx, store.OpenOptions{DBPath: filepath.Join(dir, "leankg.db"), Mode: store.RW})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	el := func(path, name, kind string, line int) store.Element {
		return store.Element{QualifiedName: path + "::" + name, ElementType: kind, Name: name, FilePath: path, LineStart: line, LineEnd: line + 1, Language: "go"}
	}
	if err := st.UpsertElements(ctx, []store.Element{
		el("a/session.go", "createSession", "function", 3),
		el("a/session.go", "createSessionForUser", "function", 9),
		el("b/store.go", "recreateSessions", "method", 4),
		el("b/store.go", "CreateSessionRow", "type", 20),
		el("createsession/main.go", "main", "function", 1),
		el("c/name.go", "ÉtatDeSession", "function", 2),
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertRelationships(ctx, []store.Relationship{
		{Source: "createsession/main.go::main", Target: "a/session.go::createSession", RelType: "calls", Confidence: 0.95, Metadata: map[string]any{"resolution_method": "typed"}},
	}); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(APIHandler(core.New(noFullRead{st}, core.Options{ProjectDir: dir}), nil))
	t.Cleanup(srv.Close)
	return srv
}

func TestSearchReadsOnlyWhatMatches(t *testing.T) {
	srv := findServer(t)
	for query, want := range map[string][]string{
		// the exact name first, then names that contain it, shortest first; the
		// last one matches by its folder
		"q=createSession":                           {"createSession", "main", "CreateSessionRow", "recreateSessions", "createSessionForUser"},
		"q=createSession&element_type=function":     {"createSession", "main", "createSessionForUser"},
		"q=createSession&file_path=b/":              {"CreateSessionRow", "recreateSessions"},
		"q=" + url.QueryEscape("état"):              {"ÉtatDeSession"},
		"q=nothing_has_this_name":                   {},
		"q=createSession&element_type=no_such_kind": {},
	} {
		var env struct {
			Data  []searchHit `json:"data"`
			Error string      `json:"error"`
		}
		if code := getJSON(t, srv.URL+"/api/search?"+query, &env); code != http.StatusOK {
			t.Fatalf("%s: %d %s", query, code, env.Error)
		}
		got := []string{}
		for _, h := range env.Data {
			got = append(got, h.Name)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: %q, want %q", query, got, want)
		}
	}
}

func TestMapsReadOnlyWhatTheyDraw(t *testing.T) {
	srv := findServer(t)
	var m struct {
		Data  callMap `json:"data"`
		Error string  `json:"error"`
	}
	if code := getJSON(t, srv.URL+"/api/graph/map?symbol=createSession", &m); code != http.StatusOK {
		t.Fatalf("map: %d %s", code, m.Error)
	}
	if len(m.Data.Nodes) != 2 || m.Data.Focus.Line != 3 || m.Data.Nodes[1].Name != "main" || !m.Data.Nodes[1].EntryPoint {
		t.Errorf("map: %+v", m.Data)
	}
	var f struct {
		Data  fileImpact `json:"data"`
		Error string     `json:"error"`
	}
	if code := getJSON(t, srv.URL+"/api/graph/file?path=a/session.go", &f); code != http.StatusOK {
		t.Fatalf("file: %d %s", code, f.Error)
	}
	if len(f.Data.Impact) != 1 || f.Data.Impact[0].QualifiedName != "createsession/main.go::main" {
		t.Errorf("file impact: %+v", f.Data)
	}
	if code := getJSON(t, srv.URL+"/api/graph/file?path=no/such.go", &f); code != http.StatusNotFound {
		t.Errorf("an unknown file answers %d", code)
	}
}
