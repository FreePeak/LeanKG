package dashboard

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/FreePeak/LeanKG/internal/gitobj/gittest"
	"github.com/FreePeak/LeanKG/internal/telemetry"
)

type stateCode struct {
	Code
	elements   int
	incomplete bool
}

func (c stateCode) Status(context.Context) (map[string]any, error) {
	return map[string]any{"elements": c.elements, "freshness": "fresh"}, nil
}
func (c stateCode) IndexIncomplete(context.Context) (bool, error) { return c.incomplete, nil }
func (c stateCode) Indexed(context.Context) (bool, error)         { return c.elements > 0 || c.incomplete, nil }

// fakeIndex records each run and holds it until told or stopped.
type fakeIndex struct {
	mu     sync.Mutex
	runs   []string
	active int
	most   int
	next   chan error
}

func (f *fakeIndex) run(ctx context.Context, dir string, rebuild bool) (int, error) {
	f.mu.Lock()
	what := filepath.Base(dir)
	if rebuild {
		what += " rebuild"
	}
	f.runs = append(f.runs, what)
	f.active++
	f.most = max(f.most, f.active)
	f.mu.Unlock()
	defer func() {
		f.mu.Lock()
		f.active--
		f.mu.Unlock()
	}()
	select {
	case err := <-f.next:
		return 3, err
	case <-ctx.Done():
		return 0, errors.New("stopped")
	}
}

func (f *fakeIndex) seen() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.runs...)
}

// probeOf answers the index probe of the fake codes.
func probeOf(codes map[string]stateCode) func() (func(context.Context, string) bool, func()) {
	return func() (func(context.Context, string) bool, func()) {
		return func(ctx context.Context, dir string) bool {
			yes, _ := codes[dir].Indexed(ctx)
			return yes
		}, func() {}
	}
}

type indexFixture struct {
	opened              map[string]bool
	srv                 *Server
	idx                 *fakeIndex
	home, root          string
	repo, parent, plain string
	leankg              string
}

// indexSetup serves two indexed projects and one without an index; the ledger
// also has look-ups of a repository that has none. parent holds two
// repositories, plain is a folder without git.
func indexSetup(t *testing.T, mutate func(*Options)) indexFixture {
	t.Helper()
	gittest.SkipWithoutGit(t)
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	at := func(name string) string { return filepath.Join(root, "home", name) }
	f := indexFixture{opened: map[string]bool{}, idx: &fakeIndex{next: make(chan error)}, root: root, home: at(""), repo: at("repo"), parent: at("parent"), plain: at("plain"), leankg: at("leankg-home")}
	for _, dir := range []string{f.repo, filepath.Join(f.parent, "one"), filepath.Join(f.parent, "deep", "two")} {
		gittest.WriteFile(t, dir, "a.go", "package a\n")
		gittest.WriteFile(t, dir, "b.go", "package a\n")
		gittest.Git(t, dir, "init", "-q")
		gittest.Git(t, dir, "add", ".")
		gittest.Git(t, dir, "commit", "-qm", "init")
	}
	gittest.WriteFile(t, f.plain, "a.go", "package a\n")
	gittest.WriteFile(t, f.plain, "node_modules/dep/index.js", "x\n")
	gittest.WriteFile(t, f.home, ".hidden/x", "x\n")
	gittest.WriteFile(t, f.leankg, "keep", "x\n")
	if err := os.Symlink(f.leankg, at("link")); err != nil {
		t.Fatal(err)
	}
	st, err := telemetry.OpenStore(context.Background(), f.leankg, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{f.plain, at("alpha")} {
		c := telemetry.CallEvent{ID: "c" + filepath.Base(p), TS: time.Now(), Method: telemetry.MethodToolsCall, Tool: "query", Action: "callers", Project: p, Outcome: "ok"}
		if err := st.InsertCalls(context.Background(), []telemetry.CallEvent{c}); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	served := []string{at("alpha"), at("beta"), at("empty")}
	codes := map[string]stateCode{served[0]: {elements: 5}, served[1]: {incomplete: true}, served[2]: {}}
	for _, dir := range served {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	opts := Options{Home: f.leankg, UserHome: f.home,
		Dirs: func() []string { return served },
		Open: func(_ context.Context, dir string) (Code, func(), error) {
			f.opened[dir] = true
			return codes[dir], func() {}, nil
		},
		Probe: probeOf(codes),
		Index: f.idx.run,
	}
	if mutate != nil {
		mutate(&opts)
	}
	if f.srv, err = New(opts); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); f.srv.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	return f
}

// local sends a request as a browser on this machine does.
func local(h http.Handler, method, path string, hdr map[string]string, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.RemoteAddr, req.Host = "127.0.0.1:50000", "127.0.0.1:9701"
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func (f indexFixture) post(t *testing.T, path, body string) (int, string) {
	t.Helper()
	rec := local(f.srv.Handler(), http.MethodPost, apiPrefix+path, map[string]string{"Origin": "http://127.0.0.1:9701", "X-CSRF-Token": f.srv.csrf}, body)
	return rec.Code, rec.Body.String()
}

func (f indexFixture) state(t *testing.T) indexStatus {
	t.Helper()
	req := local(f.srv.Handler(), http.MethodGet, apiPrefix+"index", nil, "")
	var out indexStatus
	if err := json.Unmarshal(req.Body.Bytes(), &out); err != nil {
		t.Fatalf("%d %s", req.Code, req.Body.String())
	}
	return out
}

func (f indexFixture) wait(t *testing.T, want ...string) indexStatus {
	t.Helper()
	var got indexStatus
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		got = f.state(t)
		states := []string{}
		for _, j := range got.Jobs {
			states = append(states, j.Project+" "+j.State)
		}
		if equalStrings(states, want) {
			return got
		}
	}
	t.Fatalf("jobs = %+v, want %v", got.Jobs, want)
	return got
}

func equalStrings(a, b []string) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

func TestUpdateAllRunsIndexedProjectsOneAtATime(t *testing.T) {
	f := indexSetup(t, nil)
	for range 2 { // the second click joins the run
		if code, body := f.post(t, "index", `{"all":true}`); code != http.StatusAccepted {
			t.Fatalf("%d %s", code, body)
		}
	}
	f.wait(t, "alpha running", "beta waiting")
	f.idx.next <- nil
	f.wait(t, "alpha done", "beta running")
	f.idx.next <- errors.New("another LeanKG process is indexing this project")
	got := f.wait(t, "alpha done", "beta failed")
	if got.Running || got.Jobs[0].Files != 3 || got.Jobs[1].Reason != "another LeanKG process is indexing this project" {
		t.Errorf("%+v", got)
	}
	if runs := f.idx.seen(); !equalStrings(runs, []string{"alpha", "beta"}) || f.idx.most != 1 {
		t.Errorf("runs %v, at most %d at once", runs, f.idx.most)
	}
}

func TestStopEndsTheRunningAndTheWaiting(t *testing.T) {
	f := indexSetup(t, nil)
	f.post(t, "index", `{"all":true}`)
	f.wait(t, "alpha running", "beta waiting")
	if code, body := f.post(t, "index/stop", ""); code != http.StatusAccepted {
		t.Fatalf("%d %s", code, body)
	}
	f.wait(t, "alpha stopped", "beta stopped")
	if runs := f.idx.seen(); len(runs) != 1 {
		t.Errorf("runs %v", runs)
	}
}

func TestRebuildOneProject(t *testing.T) {
	f := indexSetup(t, nil)
	if code, body := f.post(t, "index", `{"project":"alpha","rebuild":true}`); code != http.StatusAccepted {
		t.Fatalf("%d %s", code, body)
	}
	if got := f.wait(t, "alpha running"); got.Jobs[0].First {
		t.Errorf("a rebuild of an index is not a first index: %+v", got.Jobs[0])
	}
	f.idx.next <- nil
	f.wait(t, "alpha done")
	if runs := f.idx.seen(); !equalStrings(runs, []string{"alpha rebuild"}) {
		t.Errorf("runs %v", runs)
	}
}

// decode posts body to path and reads the answer into v.
func (f indexFixture) decode(t *testing.T, path, at string, v any) int {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"path": at})
	code, out := f.post(t, path, string(body))
	if code == http.StatusOK {
		if err := json.Unmarshal([]byte(out), v); err != nil {
			t.Fatal(err)
		}
	}
	return code
}

func TestOnlyProjectsWithAnIndexAreListed(t *testing.T) {
	f := indexSetup(t, nil)
	caps := getJSON(t, f.srv, apiPrefix+"capabilities").(map[string]any)
	states := map[string]any{}
	for _, p := range caps["projects"].([]any) {
		m := p.(map[string]any)
		states[m["name"].(string)] = m["index"].(map[string]any)["state"]
	}
	if len(states) != 2 || states["alpha"] != "fresh" || states["beta"] != "incomplete" {
		t.Errorf("states %v", states)
	}
	// The look-ups of a folder without an index stay in the totals.
	over := getJSON(t, f.srv, apiPrefix+"overview").(map[string]any)
	if n := over["totals"].(map[string]any)["lookups"]; n != float64(2) {
		t.Errorf("look-ups in the totals: %v", n)
	}
}

func TestOnlyListedProjectsAreOpened(t *testing.T) {
	f := indexSetup(t, nil)
	var facts folderFacts
	var list folderListing
	for _, dir := range []string{f.repo, f.plain, filepath.Join(f.home, "empty")} {
		f.decode(t, "index/folder", dir, &facts)
		f.decode(t, "index/folders", dir, &list)
	}
	getJSON(t, f.srv, apiPrefix+"capabilities")
	if len(f.opened) != 2 || !f.opened[filepath.Join(f.home, "alpha")] || !f.opened[filepath.Join(f.home, "beta")] {
		t.Errorf("opened %v", f.opened)
	}
}

func TestFolderChooser(t *testing.T) {
	f := indexSetup(t, nil)
	var list folderListing
	if code := f.decode(t, "index/folders", "", &list); code != http.StatusOK {
		t.Fatal(code)
	}
	names := []string{}
	for _, e := range list.Entries {
		names = append(names, e.Name)
	}
	if list.Path != f.home || !equalStrings(names, []string{"repo", "alpha", "beta", "empty", "leankg-home", "link", "parent", "plain"}) || !list.Entries[0].Git || !list.Entries[1].Indexed || list.Limit != folderLimit || list.Cut {
		t.Errorf("%+v", list)
	}
	for _, c := range []struct {
		path, refusal string
		git           bool
		files         int
	}{
		{path: f.repo, git: true, files: 2},
		{path: f.repo + "/../repo/", git: true, files: 2},
		{path: f.plain, files: 1},
		{path: f.home, refusal: "home folder"},
		{path: f.root, refusal: "home folder"},
		{path: "/", refusal: "top of the file system"},
		{path: f.leankg, refusal: "LeanKG's own"},
		{path: filepath.Join(f.home, "link"), refusal: "LeanKG's own"},
		{path: f.home + "/none", refusal: "not on this machine"},
		{path: filepath.Join(f.plain, "a.go"), refusal: "not a folder"},
	} {
		var got folderFacts
		if code := f.decode(t, "index/folder", c.path, &got); code != http.StatusOK {
			t.Fatalf("%s: %d", c.path, code)
		}
		if c.refusal == "" && (got.Refusal != "" || got.Git != c.git || got.Files != c.files) || c.refusal != "" && !strings.Contains(got.Refusal, c.refusal) {
			t.Errorf("%s: %+v", c.path, got)
		}
		body, _ := json.Marshal(map[string]any{"path": c.path, "confirm": true})
		if c.refusal != "" {
			if code, out := f.post(t, "index", string(body)); code != http.StatusConflict {
				t.Errorf("start %s: %d %s", c.path, code, out)
			}
		}
	}
	// A folder of repositories is listed and is not one project.
	if code, out := f.post(t, "index", pathBody(f.parent)); code != http.StatusConflict || !strings.Contains(out, "several repositories") {
		t.Errorf("parent: %d %s", code, out)
	}
	var none folderFacts
	if code := f.decode(t, "index/folder", "relative/path", &none); code != http.StatusBadRequest {
		t.Errorf("relative: %d", code)
	}
	for _, path := range []string{"/", f.leankg, filepath.Join(f.home, "link")} {
		if code := f.decode(t, "index/folders", path, &list); code != http.StatusConflict {
			t.Errorf("list %s: %d", path, code)
		}
	}
	if len(f.idx.seen()) != 0 {
		t.Errorf("ran %v", f.idx.seen())
	}
}

func TestIndexAChosenFolder(t *testing.T) {
	f := indexSetup(t, nil)
	body, _ := json.Marshal(map[string]any{"path": f.plain})
	if code, out := f.post(t, "index", string(body)); code != http.StatusConflict {
		t.Fatalf("a plain folder without confirmation: %d %s", code, out)
	}
	body, _ = json.Marshal(map[string]any{"path": f.repo})
	if code, out := f.post(t, "index", string(body)); code != http.StatusAccepted {
		t.Fatalf("%d %s", code, out)
	}
	got := f.wait(t, " running")
	if got.Jobs[0].Root != f.repo || got.Jobs[0].Name != "repo" || !got.Jobs[0].First {
		t.Errorf("%+v", got.Jobs[0])
	}
	f.idx.next <- nil
	f.wait(t, " done")
}

func TestIndexActionsAreRefused(t *testing.T) {
	f := indexSetup(t, nil)
	h := f.srv.Handler()
	body := `{"all":true}`
	// A name that resolves to this machine for another site (DNS rebinding):
	// Origin and Host agree, so the loopback Host rule has to refuse it.
	for _, path := range []string{"index", "index/stop", "index/folders", "index/folder"} {
		req := httptest.NewRequest(http.MethodPost, apiPrefix+path, strings.NewReader(`{"path":""}`))
		req.Host = "rebind.example:9701"
		req.Header.Set("Origin", "http://rebind.example:9701")
		req.Header.Set("X-CSRF-Token", f.srv.csrf)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Errorf("rebound host %s: %d %s", path, rec.Code, rec.Body.String())
		}
	}
	for name, hdr := range map[string]map[string]string{
		"no token":     {"Origin": "http://127.0.0.1:9701"},
		"other origin": {"Origin": "http://evil.example", "X-CSRF-Token": f.srv.csrf},
		"proxied":      {"Origin": "http://127.0.0.1:9701", "X-CSRF-Token": f.srv.csrf, "X-Forwarded-For": "10.0.0.9"},
	} {
		for _, path := range []string{"index", "index/stop", "index/folders", "index/folder"} {
			if rec := local(h, http.MethodPost, apiPrefix+path, hdr, body); rec.Code != http.StatusForbidden {
				t.Errorf("%s %s: %d", name, path, rec.Code)
			}
		}
	}
	for name, c := range map[string]struct {
		body string
		want int
	}{
		"two things": {`{"path":"/tmp","all":true}`, http.StatusBadRequest},
		"unknown id": {`{"project":"/tmp"}`, http.StatusNotFound},
		"nothing":    {`{}`, http.StatusBadRequest},
	} {
		if code, out := f.post(t, "index", c.body); code != c.want {
			t.Errorf("%s: %d %s", name, code, out)
		}
	}
	if len(f.idx.seen()) != 0 {
		t.Errorf("ran %v", f.idx.seen())
	}
	remote := indexSetup(t, func(o *Options) { o.AllowRemote, o.Token = true, "t" })
	rec := local(remote.srv.Handler(), http.MethodPost, apiPrefix+"index", map[string]string{"Authorization": "Bearer t", "Origin": "http://127.0.0.1:9701", "X-CSRF-Token": remote.srv.csrf}, body)
	if rec.Code != http.StatusForbidden {
		t.Errorf("remote: %d", rec.Code)
	}
	none := indexSetup(t, func(o *Options) { o.Index = nil })
	if got := none.state(t); got.Actions || got.CSRFToken != "" {
		t.Errorf("without a runner: %+v", got)
	}
	if code, _ := none.post(t, "index", body); code != http.StatusForbidden {
		t.Errorf("without a runner: %d", code)
	}
}

func TestServerStopEndsTheRunAndWaits(t *testing.T) {
	idx := &fakeIndex{next: make(chan error)}
	f := indexSetup(t, nil)
	f.srv.jobs.run = idx.run
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); f.srv.Run(ctx) }()
	f.post(t, "index", `{"all":true}`)
	f.wait(t, "alpha running", "beta waiting")
	cancel()
	<-done
	idx.mu.Lock()
	defer idx.mu.Unlock()
	if idx.active != 0 || len(idx.runs) != 1 {
		t.Errorf("active %d, runs %v", idx.active, idx.runs)
	}
}
