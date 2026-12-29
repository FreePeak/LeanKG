package dashboard

// Choosing the folder that holds several repositories.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/telemetry"
)

// grouped serves repositories at the given paths under one root; refused ones
// are folders the reader may not see. Each has as many look-ups as lookups says.
func grouped(t *testing.T, repos []string, refused []string, lookups map[string]int, run IndexFunc) (*Server, map[string]string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("LEANKG_HOME", home)
	t.Setenv("LEANKG_TELEMETRY", "")
	root := index.CanonicalRoot(t.TempDir())
	st, err := telemetry.OpenStore(context.Background(), home, false)
	if err != nil {
		t.Fatal(err)
	}
	dirs, served := map[string]string{}, []string{}
	calls := []telemetry.CallEvent{}
	for _, name := range repos {
		dir := filepath.Join(root, name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		dirs[name] = dir
		served = append(served, dir)
		for i := range lookups[name] {
			c := telemetry.CallEvent{ID: name + "-" + string(rune('a'+i)), TS: time.Now().Add(-time.Duration(i+1) * time.Minute), Method: telemetry.MethodToolsCall,
				Tool: "query", Action: "callers", Project: dir, SessionID: "s-" + name, ArgsRedacted: `{"query":"Parse"}`,
				Outcome: "error:LEANKG_ERROR_INDEX_UNAVAILABLE", LatencyMS: 5}
			c.ClientName = "claude-code"
			calls = append(calls, c)
		}
	}
	if err := st.InsertCalls(context.Background(), calls); err != nil {
		t.Fatal(err)
	}
	_ = st.Close()
	srv := testServer(t, home, func(o *Options) {
		o.Now, o.UserHome, o.Index = nil, filepath.Join(root, "home"), run
		o.Dirs = func() []string { return served }
		o.Probe = func() (func(context.Context, string) bool, func()) {
			return func(context.Context, string) bool { return true }, func() {}
		}
		o.Add = func(_ context.Context, dir string) bool {
			return !slices.ContainsFunc(refused, func(name string) bool { return dir == filepath.Join(root, name) })
		}
	})
	t.Cleanup(srv.led.close)
	return srv, dirs
}

type listedFolders struct {
	Projects []project `json:"projects"`
	Folders  []struct {
		ID    string   `json:"id"`
		Name  string   `json:"name"`
		Repos []string `json:"repos"`
	} `json:"folders"`
}

func folderList(t *testing.T, srv *Server) listedFolders {
	t.Helper()
	rec := do(t, srv.Handler(), http.MethodGet, apiPrefix+"capabilities", nil, "")
	var out listedFolders
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("%d %s: %v", rec.Code, rec.Body.String(), err)
	}
	return out
}

// offered is "name: repo, repo" for each folder.
func offered(t *testing.T, srv *Server) []string {
	out := []string{}
	for _, f := range folderList(t, srv).Folders {
		out = append(out, f.Name+": "+strings.Join(f.Repos, " "))
	}
	return out
}

func TestFoldersOffered(t *testing.T) {
	for _, c := range []struct {
		why            string
		repos, refused []string
		want           []string
	}{
		{"two below one folder", []string{"os/a", "os/b", "other/c"}, nil, []string{"os: a b"}},
		{"one deeper still belongs to it", []string{"os/a", "os/go/b"}, nil, []string{"os: a b"}},
		{"a folder inside another is offered too", []string{"os/a", "os/b", "os/x/c", "os/x/d"}, nil, []string{"os: a b c d", "x: c d"}},
		{"an outer folder does not hide the inner one", []string{"w/os/a", "w/os/b", "w/os/c", "w/os/d", "w/x/e", "w/y/f"}, nil, []string{"w: a b c d e f", "os: a b c d"}},
		{"an outer folder needs two of its own", []string{"w/os/a", "w/os/b", "w/x/e"}, nil, []string{"os: a b"}},
		{"two folders of their own", []string{"w/be/a", "w/be/b", "w/app/c", "w/app/d"}, nil, []string{"app: c d", "be: a b"}},
		{"not the home folder", []string{"home/a", "home/b"}, nil, []string{}},
		{"not a folder that is indexed", []string{"mono", "mono/sub", "mono/sub2"}, nil, []string{}},
		{"a hidden repository is not counted", []string{"os/a", "os/b", "os/secret"}, []string{"os/secret"}, []string{"os: a b"}},
		{"one visible repository is no folder", []string{"os/a", "os/secret"}, []string{"os/secret"}, []string{}},
	} {
		t.Run(c.why, func(t *testing.T) {
			srv, _ := grouped(t, c.repos, c.refused, nil, nil)
			if got := offered(t, srv); !slices.Equal(got, c.want) {
				t.Errorf("offered %q, want %q", got, c.want)
			}
		})
	}
}

func TestFolderFiguresAreItsRepositories(t *testing.T) {
	srv, _ := grouped(t, []string{"os/a", "os/b", "os/secret", "other/c"}, []string{"os/secret"},
		map[string]int{"os/a": 2, "os/b": 1, "os/secret": 3, "other/c": 4}, nil)
	folders := folderList(t, srv).Folders
	if len(folders) != 1 {
		t.Fatalf("folders %+v", folders)
	}
	q := "?project=" + strings.ReplaceAll(folders[0].ID, "/", "%2F")
	totals := getJSON(t, srv, apiPrefix+"overview"+q).(map[string]any)["totals"].(map[string]any)
	if totals["lookups"] != 3.0 {
		t.Errorf("look-ups %v, want 3", totals["lookups"])
	}
	for _, path := range []string{"overview", "sessions", "failures", "sessions/s-os%2Fa", "memory", "knowledge"} {
		rec := do(t, srv.Handler(), http.MethodGet, apiPrefix+path+q, nil, "")
		if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "secret") {
			t.Errorf("%s: %d %s", path, rec.Code, rec.Body.String())
		}
	}
	// Every row says which repository it is of.
	rows := getJSON(t, srv, apiPrefix+"sessions"+q).([]any)
	got := []string{}
	for _, r := range rows {
		for _, repo := range r.(map[string]any)["repos"].([]any) {
			got = append(got, repo.(string))
		}
	}
	slices.Sort(got)
	if !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("repositories of the sessions %q", got)
	}
	failed := getJSON(t, srv, apiPrefix+"failures"+q).(map[string]any)["causes"].([]any)[0].(map[string]any)["calls"].([]any)
	if len(failed) != 3 || failed[0].(map[string]any)["repos"] == nil {
		t.Errorf("failed calls %+v", failed)
	}
	// One project is answered as before.
	if rows := getJSON(t, srv, apiPrefix+"sessions?project=a").([]any); len(rows) != 1 || rows[0].(map[string]any)["repos"] != nil {
		t.Errorf("one project: %+v", rows)
	}
	if rec := do(t, srv.Handler(), http.MethodGet, apiPrefix+"overview?project=folder%2Fos~00000000", nil, ""); rec.Code != http.StatusNotFound {
		t.Errorf("unknown folder: %d", rec.Code)
	}
}

func TestFolderUpdateAll(t *testing.T) {
	f := &fakeIndex{next: make(chan error, 8)}
	for range 4 {
		f.next <- nil
	}
	srv, _ := grouped(t, []string{"os/a", "os/b", "os/secret", "other/c"}, []string{"os/secret"}, nil, f.run)
	id := folderList(t, srv).Folders[0].ID
	rec := local(srv.Handler(), http.MethodPost, apiPrefix+"index", map[string]string{"X-CSRF-Token": srv.csrf, "Origin": "http://127.0.0.1:9701", "Content-Type": "application/json"}, `{"project":"`+id+`"}`)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	srv.jobs.wg.Wait()
	if got := f.seen(); !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("indexed %q", got)
	}
}

// The ledger's limit counts the folder's rows, not those of other projects.
func TestFolderLimitCountsItsRowsOnly(t *testing.T) {
	srv, dirs := grouped(t, []string{"os/a", "os/b", "other/c"}, nil, map[string]int{"os/a": 3, "os/b": 2}, nil)
	ctx := context.Background()
	st, err := telemetry.OpenStore(ctx, srv.opts.Home, false)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	// Many newer rows of another project.
	for i := range 50 {
		at := time.Now().Add(time.Duration(i) * time.Second)
		id := fmt.Sprintf("other-%02d", i)
		c := telemetry.CallEvent{ID: id, TS: at, Method: telemetry.MethodToolsCall, Tool: "query", Action: "callers", Project: dirs["other/c"], SessionID: "s" + id, Outcome: "ok"}
		c.ClientName = "claude-code"
		if err := st.InsertCalls(ctx, []telemetry.CallEvent{c}); err != nil {
			t.Fatal(err)
		}
		m := telemetry.MemoryEvent{ID: id, TS: at, Verb: "recall"}
		m.Cwd = dirs["other/c"]
		if err := st.InsertMemoryEvents(ctx, []telemetry.MemoryEvent{m}); err != nil {
			t.Fatal(err)
		}
	}
	for i := range 3 {
		ev := telemetry.MemoryEvent{ID: fmt.Sprintf("mine-%d", i), TS: time.Now().Add(-time.Duration(i+1) * time.Hour), Verb: "recall"}
		ev.Cwd = dirs["os/a"]
		if err := st.InsertMemoryEvents(ctx, []telemetry.MemoryEvent{ev}); err != nil {
			t.Fatal(err)
		}
	}
	all, err := srv.projects(ctx, st)
	if err != nil {
		t.Fatal(err)
	}
	folders := srv.folders(all)
	i := slices.IndexFunc(folders, func(f folder) bool { return f.Name == "os" })
	f := newFolderStore(st, folders[i].members)
	for _, c := range []struct {
		limit, offset int
		calls         []string
		sessions, mem int
	}{
		{0, 0, []string{"os/b-a", "os/a-a", "os/b-b", "os/a-b", "os/a-c"}, 2, 3},
		{4, 0, []string{"os/b-a", "os/a-a", "os/b-b", "os/a-b"}, 2, 3},
		{2, 4, []string{"os/a-c"}, 0, 0},
		{1, 1, []string{"os/a-a"}, 1, 1},
		{0, 3, []string{"os/a-b", "os/a-c"}, 0, 0},
	} {
		q := telemetry.CallFilter{Limit: c.limit, Offset: c.offset}
		calls, err := f.Calls(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		got := []string{}
		for _, x := range calls {
			got = append(got, x.ID)
		}
		sessions, err := f.Sessions(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		mem, err := f.MemoryEvents(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got, c.calls) || len(sessions) != c.sessions || len(mem) != c.mem {
			t.Errorf("limit %d offset %d: calls %q, %d sessions, %d memory events; want %q, %d, %d",
				c.limit, c.offset, got, len(sessions), len(mem), c.calls, c.sessions, c.mem)
		}
	}
}
