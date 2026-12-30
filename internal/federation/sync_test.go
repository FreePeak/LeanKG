package federation

// Batched push tests: a client store pushing to a real receiver over HTTP, the
// shape `leankg push` and a hub have.

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/FreePeak/LeanKG/internal/auth"
	"github.com/FreePeak/LeanKG/internal/httpx"
	"github.com/FreePeak/LeanKG/internal/store"
)

// hub is a receiver behind the REST gate, with a log of what reached it.
type hub struct {
	st  store.Backend
	url string

	mu      sync.Mutex
	pushes  int
	largest int
	// failPush, when positive, answers that push request (1-based) with 500
	// instead of applying it.
	failPush int
}

func newHub(t *testing.T) *hub {
	t.Helper()
	clearTokenEnv(t)
	h := &hub{st: openStore(t)}
	mux := http.NewServeMux()
	Register(mux, Receiver(h.st, "/srv/hub"))
	gated := auth.MiddlewareWithStore(h.st, mux)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(strings.NewReader(string(body)))
		h.mu.Lock()
		h.largest = max(h.largest, len(body))
		fail := false
		if r.URL.Path == PushPath {
			h.pushes++
			fail = h.pushes == h.failPush
		}
		h.mu.Unlock()
		if fail {
			httpx.WriteMessage(w, http.StatusInternalServerError, "boom")
			return
		}
		gated.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	h.url = srv.URL
	return h
}

// push pushes st to the hub as the service named source.
func (h *hub) push(t *testing.T, st store.Backend, source string) PushResult {
	t.Helper()
	res, err := Push(context.Background(), st, Options{Remote: h.url, Token: "t", Env: "local", ProjectDir: "/x/" + source})
	if err != nil {
		t.Fatalf("push: %v", err)
	}
	return res
}

func (h *hub) mustPush(t *testing.T, st store.Backend, source string) PushResult {
	t.Helper()
	res := h.push(t, st, source)
	if res.Failed() {
		t.Fatalf("push failed: %s", res.Message())
	}
	return res
}

// function is one element of file, named qn.
func function(qn, file string) store.Element {
	return store.Element{QualifiedName: qn, ElementType: "function", Name: qn, FilePath: file, LineStart: 1, LineEnd: 2, Language: "go"}
}

func calls(source, target string) store.Relationship {
	return store.Relationship{Source: source, Target: target, RelType: "calls", Confidence: 0.8}
}

func put(t *testing.T, st store.Backend, els []store.Element, rels []store.Relationship) {
	t.Helper()
	if err := st.UpsertElements(context.Background(), els); err != nil {
		t.Fatalf("upsert elements: %v", err)
	}
	if err := st.UpsertRelationships(context.Background(), rels); err != nil {
		t.Fatalf("upsert relationships: %v", err)
	}
}

// reindex replaces file in st the way the indexer does: drop, then write.
func reindex(t *testing.T, st store.Backend, file string, els []store.Element, rels []store.Relationship) {
	t.Helper()
	if err := st.DeleteByFile(context.Background(), file); err != nil {
		t.Fatalf("delete %s: %v", file, err)
	}
	put(t, st, els, rels)
}

// rows lists a store's qualified names and edges, sorted by the store's order.
func rows(t *testing.T, st store.Backend) string {
	t.Helper()
	els, err := st.Elements(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	rels, err := st.RelationshipsAll(context.Background(), maxRelationships)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range els {
		out = append(out, e.QualifiedName)
	}
	edges := map[string]bool{}
	for _, r := range rels {
		edges[r.Source+">"+r.Target] = true
	}
	return strings.Join(out, " ") + " | " + fmt.Sprint(edges)
}

// bigGraph is a graph whose push document is several times the request cap.
func bigGraph(t *testing.T, st store.Backend) int {
	t.Helper()
	const n = 3000
	els := make([]store.Element, 0, n)
	rels := make([]store.Relationship, 0, n)
	for i := range n {
		e := function(fmt.Sprintf("pkg.F%04d", i), fmt.Sprintf("f%02d.go", i%40))
		e.Metadata = map[string]any{"signature": strings.Repeat("x", 600)}
		els = append(els, e)
		rels = append(rels, calls(e.QualifiedName, "pkg.F0000"))
	}
	put(t, st, els, rels)
	return n
}

func TestPushSplitsAGraphOverTheCapIntoBatches(t *testing.T) {
	h := newHub(t)
	client := openStore(t)
	n := bigGraph(t, client)

	res := h.mustPush(t, client, "svc-a")

	if res.Elements != n || res.Relationships != n {
		t.Errorf("sent %d elements / %d relationships, want %d/%d", res.Elements, res.Relationships, n, n)
	}
	if got := elementCount(t, h.st); got != n {
		t.Errorf("hub holds %d elements, want %d", got, n)
	}
	if h.pushes < 2 || h.largest > httpx.MaxBodyBytes {
		t.Errorf("pushes = %d, largest body = %d, want several requests under %d", h.pushes, h.largest, httpx.MaxBodyBytes)
	}
}

func TestPushRemovesASymbolDeletedLocally(t *testing.T) {
	h := newHub(t)
	client := openStore(t)
	put(t, client, []store.Element{function("a.Keep", "a.go"), function("a.Gone", "a.go")},
		[]store.Relationship{calls("a.Gone", "a.Keep"), calls("a.Keep", "a.Gone")})
	h.mustPush(t, client, "svc-a")

	reindex(t, client, "a.go", []store.Element{function("a.Keep", "a.go")}, nil)
	h.mustPush(t, client, "svc-a")

	if got, want := rows(t, h.st), rows(t, client); got != want {
		t.Errorf("hub = %s, want %s", got, want)
	}
}

// TestPushRemovesADeletedFileOfItsOwnSourceOnly: rows the hub indexed itself
// and rows another source pushed survive, whatever one source deletes.
func TestPushRemovesADeletedFileOfItsOwnSourceOnly(t *testing.T) {
	h := newHub(t)
	// The hub's own index of hub.go and a hand-written row with no file record.
	put(t, h.st, []store.Element{function("hub.Own", "hub.go"), function("note.Own", "note.md")},
		[]store.Relationship{calls("hub.Own", "note.Own")})
	if err := h.st.UpsertFiles(context.Background(), []store.FileRecord{{Path: "hub.go", ContentHash: "h"}}); err != nil {
		t.Fatal(err)
	}
	other := openStore(t)
	put(t, other, []store.Element{function("b.Other", "b.go")}, []store.Relationship{calls("b.Other", "hub.Own")})
	h.mustPush(t, other, "svc-b")

	client := openStore(t)
	put(t, client, []store.Element{
		function("a.Gone", "a.go"), function("hub.Own", "hub.go"), function("note.Own", "note.md"), function("b.Other", "b.go"),
	}, []store.Relationship{calls("a.Gone", "hub.Own"), calls("hub.Own", "note.Own"), calls("b.Other", "hub.Own")})
	h.mustPush(t, client, "svc-a")

	for _, file := range []string{"a.go", "hub.go", "note.md", "b.go"} {
		reindex(t, client, file, nil, nil)
	}
	res, err := Push(context.Background(), client, Options{Remote: h.url, Token: "t", Env: "local", ProjectDir: "/x/svc-a", AllowEmpty: true})
	if err != nil {
		t.Fatalf("push: %v", err)
	}

	want := "b.Other hub.Own note.Own | map[b.Other>hub.Own:true hub.Own>note.Own:true]"
	if got := rows(t, h.st); got != want {
		t.Errorf("hub = %s, want %s", got, want)
	}
	if !strings.Contains(res.Message(), "2 stale rows removed") {
		t.Errorf("message = %q, want the two removed rows reported", res.Message())
	}
}

func TestPushSendsOnlyTheChangedFiles(t *testing.T) {
	h := newHub(t)
	client := openStore(t)
	put(t, client, []store.Element{function("a.A", "a.go"), function("b.B", "b.go")},
		[]store.Relationship{calls("a.A", "b.B")})
	h.mustPush(t, client, "svc-a")

	before := h.pushes
	res := h.mustPush(t, client, "svc-a")
	if res.Elements != 0 || h.pushes != before {
		t.Errorf("an unchanged graph sent %d elements in %d requests", res.Elements, h.pushes-before)
	}

	reindex(t, client, "b.go", []store.Element{function("b.B", "b.go"), function("b.New", "b.go")}, nil)
	res = h.mustPush(t, client, "svc-a")
	if res.Elements != 2 || res.Relationships != 0 {
		t.Errorf("sent %d elements / %d relationships, want b.go's 2/0", res.Elements, res.Relationships)
	}
}

// TestInterruptedPushRemovesNothingAndRepeats: removals wait for the commit, so
// a push that dies between batches leaves the old rows, and running it again
// converges.
func TestInterruptedPushRemovesNothingAndRepeats(t *testing.T) {
	h := newHub(t)
	client := openStore(t)
	put(t, client, []store.Element{function("old.Old", "old.go")}, nil)
	h.mustPush(t, client, "svc-a")

	reindex(t, client, "old.go", nil, nil)
	n := bigGraph(t, client)
	h.failPush = h.pushes + 2
	if res := h.push(t, client, "svc-a"); !res.Failed() {
		t.Fatalf("push = %q, want it to fail on the second batch", res.Message())
	}
	got := elementsByQN(t, h.st)
	if _, ok := got["old.Old"]; !ok || len(got) <= 1 || len(got) >= n {
		t.Fatalf("after the interrupted push the hub holds %d elements, old row present=%v", len(got), ok)
	}

	h.mustPush(t, client, "svc-a")
	if got, want := rows(t, h.st), rows(t, client); got != want {
		t.Errorf("hub differs from the client after the repeat")
	}
}

func TestPushNamesARowTooLargeForARequest(t *testing.T) {
	h := newHub(t)
	client := openStore(t)
	huge := function("big.Huge", "big.go")
	huge.Metadata = map[string]any{"blob": "v1"}
	put(t, client, []store.Element{huge, function("a.A", "a.go")}, nil)
	h.mustPush(t, client, "svc-a")

	huge.Metadata = map[string]any{"blob": strings.Repeat("x", httpx.MaxBodyBytes)}
	put(t, client, []store.Element{huge, function("a.New", "a.go")}, nil)
	res := h.push(t, client, "svc-a")

	if !res.Failed() || !strings.Contains(res.Message(), "big.Huge") {
		t.Fatalf("result = %q, want a failure naming big.Huge", res.Message())
	}
	got := elementsByQN(t, h.st)
	if _, ok := got["a.New"]; !ok {
		t.Error("the rows that fit were not pushed")
	}
	if _, ok := got["big.Huge"]; !ok {
		t.Error("the hub's copy of the oversized row was removed")
	}
}

// TestPushRemovesRowsAnOlderClientLeftBehind: rows written by a push that
// carried no push id (a client from before batching) belong to their source and
// go with the next push that no longer has them.
func TestPushRemovesRowsAnOlderClientLeftBehind(t *testing.T) {
	h := newHub(t)
	old := pushDoc(t, "local", "svc-a", wireElements([]store.Element{function("a.Keep", "a.go"), function("a.Gone", "a.go")}), nil)
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, h.url+PushPath, strings.NewReader(old))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()

	client := openStore(t)
	put(t, client, []store.Element{function("a.Keep", "a.go")}, nil)
	h.mustPush(t, client, "svc-a")

	if got, want := rows(t, h.st), rows(t, client); got != want {
		t.Errorf("hub = %s, want %s", got, want)
	}
}

// TestPushToAServerWithoutTheManifestSendsEverything: an older server still
// takes the batches; the client says that deletes do not reach it.
func TestPushToAServerWithoutTheManifestSendsEverything(t *testing.T) {
	var seen []servedRequest
	srv := remoteRoutes(t, map[string]remoteRoute{PushPath: {body: "{}"}}, &seen)
	client := openStore(t)
	bigGraph(t, client)

	res, err := Push(context.Background(), client, Options{Remote: srv.URL, Token: "t", ProjectDir: "/x/svc-a"})
	if err != nil || res.Failed() {
		t.Fatalf("push = %+v, %v", res.Message(), err)
	}
	var stdout, stderr strings.Builder
	res.Report(&stdout, &stderr)
	if !strings.Contains(stderr.String(), "deleted locally stay") {
		t.Errorf("stderr = %q, want the warning about deletes", stderr.String())
	}
	if len(seen) < 3 {
		t.Errorf("requests = %d, want the manifest probe and several batches", len(seen))
	}
}

// TestRemoteQueryReachesTheServer: ?project= on --remote selects the hub
// project instead of swallowing the route path.
func TestRemoteQueryReachesTheServer(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.URL.Path+"?"+r.URL.RawQuery)
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	client := openStore(t)
	seedGraph(t, client)

	if _, err := Push(context.Background(), client, Options{Remote: srv.URL + "/?project=alpha", Token: "t", ProjectDir: "/x/svc-a"}); err != nil {
		t.Fatal(err)
	}
	want := []string{"/api/v2/graph/manifest?project=alpha&service=svc-a", PushPath + "?project=alpha"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("requests = %v, want %v", got, want)
	}
}

func TestPushToAReadOnlyProjectIsRefusedWithTheWayOut(t *testing.T) {
	clearTokenEnv(t)
	dir := t.TempDir()
	rw, err := store.OpenBackend(context.Background(), store.OpenOptions{DBPath: dir + "/leankg.db", Mode: store.RW})
	if err != nil {
		t.Fatal(err)
	}
	if err := rw.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	_ = rw.Close()
	ro, err := store.OpenBackend(context.Background(), store.OpenOptions{DBPath: dir + "/leankg.db", Mode: store.RO})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ro.Close() })
	mux := http.NewServeMux()
	Register(mux, Receiver(ro, dir))
	srv := httptest.NewServer(auth.MiddlewareWithStore(ro, mux))
	t.Cleanup(srv.Close)

	client := openStore(t)
	seedGraph(t, client)
	res, err := Push(context.Background(), client, Options{Remote: srv.URL, Token: "t", ProjectDir: "/x/svc-a"})
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != http.StatusForbidden || !strings.Contains(res.Message(), "/api/v1/webhook/git") {
		t.Fatalf("result = %q, want a 403 pointing at the webhook", res.Message())
	}
}

// An empty or half-indexed store would read to the hub as "everything was
// deleted", so it is not pushed unless the removal is asked for.
func TestPushRefusesAnEmptyOrInterruptedStore(t *testing.T) {
	h := newHub(t)
	full := openStore(t)
	put(t, full, []store.Element{function("a.go::A", "a.go")}, nil)
	h.mustPush(t, full, "app")

	interrupted := openStore(t)
	put(t, interrupted, []store.Element{function("b.go::B", "b.go")}, nil)
	if err := interrupted.KVSet(context.Background(), store.IndexKVNamespace, store.IncompleteKVKey, "1"); err != nil {
		t.Fatal(err)
	}
	opts := Options{Remote: h.url, Token: "t", ProjectDir: "/x/app"}
	for name, st := range map[string]store.Backend{"empty": openStore(t), "interrupted": interrupted} {
		if _, err := Push(context.Background(), st, opts); err == nil || !strings.Contains(err.Error(), "leankg index") {
			t.Errorf("push of an %s store: %v, want a refusal that names leankg index", name, err)
		}
	}
	if !strings.Contains(rows(t, h.st), "a.go::A") {
		t.Fatalf("the hub lost the rows: %s", rows(t, h.st))
	}
	opts.AllowEmpty = true
	if res, err := Push(context.Background(), openStore(t), opts); err != nil || res.Failed() || res.Removed != 1 {
		t.Fatalf("--allow-empty push: %+v, %v", res, err)
	}
}

// Two repositories called app must not replace each other's rows: the name is
// bound to the repository that wrote it first.
func TestPushRefusesASourceNameBoundToAnotherRepository(t *testing.T) {
	h := newHub(t)
	one, two := openStore(t), openStore(t)
	put(t, one, []store.Element{function("a.go::One", "a.go")}, nil)
	put(t, two, []store.Element{function("a.go::Two", "a.go")}, nil)
	push := func(st store.Backend, name, identity string) PushResult {
		t.Helper()
		res, err := Push(context.Background(), st, Options{Remote: h.url, Token: "t", ProjectDir: "/x/app", Name: name, Identity: identity})
		if err != nil {
			t.Fatalf("push: %v", err)
		}
		return res
	}
	if res := push(one, "", "repo-one"); res.Failed() {
		t.Fatalf("first push: %s", res.Message())
	}
	if res := push(two, "", "repo-two"); !res.Failed() || !strings.Contains(res.Message(), "--name") {
		t.Errorf("another repository under the same name: %s", res.Message())
	}
	commit := fmt.Sprintf(`{"service":"app","identity":"repo-two","push_id":%q,"files":["a.go"]}`, time.Now().UTC().Format(pushIDLayout))
	resp, err := http.Post(h.url+CommitPath, "application/json", strings.NewReader(commit))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Errorf("commit from another repository = %d, want 409", resp.StatusCode)
	}
	if got := rows(t, h.st); !strings.Contains(got, "a.go::One") {
		t.Fatalf("hub = %s", got)
	}
	if res := push(two, "app-two", "repo-two"); res.Failed() {
		t.Errorf("its own name: %s", res.Message())
	}
	// A client from before identities is not checked by one.
	if res := push(one, "", ""); res.Failed() {
		t.Errorf("older client: %s", res.Message())
	}
}

func TestConfiguredName(t *testing.T) {
	dir := t.TempDir()
	if name, err := ConfiguredName(dir); name != "" || err != nil {
		t.Errorf("no file: %q, %v", name, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "leankg.yaml"), []byte("federation:\n  name: billing\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if name, err := ConfiguredName(dir); name != "billing" || err != nil {
		t.Errorf("configured: %q, %v", name, err)
	}
}

// Qualified names are not namespaced by source, so a pushed main.go::main may
// collide with one the hub indexed itself. It is skipped and reported.
func TestPushSkipsRowsThatBelongToOthers(t *testing.T) {
	h := newHub(t)
	put(t, h.st, []store.Element{function("main.go::main", "main.go")}, nil)
	client := openStore(t)
	mainElsewhere := function("main.go::main", "main.go")
	mainElsewhere.LineStart, mainElsewhere.LineEnd = 40, 50
	put(t, client, []store.Element{mainElsewhere, function("main.go::mine", "main.go")},
		[]store.Relationship{calls("main.go::main", "main.go::mine"), calls("main.go::mine", "main.go::main")})

	for _, round := range []string{"first", "second"} {
		res := h.mustPush(t, client, "app")
		if res.SkippedElements != 1 || res.SkippedRelationships != 1 || !strings.Contains(res.Message(), "not written") {
			t.Errorf("%s push: %s", round, res.Message())
		}
		hub := elementsByQN(t, h.st)
		if got := hub["main.go::main"]; got.LineStart != 1 || got.Metadata[MetaSource] != nil {
			t.Fatalf("%s push rewrote the hub's row: %+v", round, got)
		}
		if got, want := rows(t, h.st), "main.go::main main.go::mine | map[main.go::mine>main.go::main:true]"; got != want {
			t.Errorf("%s push: hub = %s, want %s", round, got, want)
		}
	}
}

// The address given to --remote can carry a credential in its userinfo or its
// query: what a push or a pull prints names the server and repeats neither.
func TestOutputNamesTheRemoteWithoutItsCredentials(t *testing.T) {
	clearTokenEnv(t)
	st := openStore(t)
	seedGraph(t, st)
	graph := graphBody(t, st, "local", "svc")
	answer := func(byPath map[string]string) string {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, ok := byPath[r.URL.Path]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_, _ = io.WriteString(w, body)
		}))
		t.Cleanup(srv.Close)
		return strings.TrimPrefix(srv.URL, "http://")
	}
	const login = "http://agentname:hunter2x@"
	for name, c := range map[string]struct{ host, remote, push, pull string }{
		"works":          {host: answer(map[string]string{GraphPath: graph, PushPath: "{}"}), push: "Pushed", pull: "Pulled"},
		"older server":   {host: answer(map[string]string{StatusPath: "{}", PushPath: "{}"}), push: "Pushed", pull: "Successfully connected to"},
		"no graph":       {host: answer(map[string]string{GraphPath: "{}", PushPath: "{}"}), push: "Pushed", pull: "with no graph document"},
		"broken answers": {host: answer(map[string]string{GraphPath: `{"elements":[1],"relationships":[]}`, PushPath: "{}", CommitPath: "no", ManifestPath: `{"files":{"gone.go":"1"},"push_id":"p"}`}), push: "decode commit answer from", pull: "decode graph from"},
		"nothing there":  {host: strings.TrimPrefix(deadRemote(t), "http://"), push: "push to", pull: "pull from"},
		"wrong port":     {remote: login + "127.0.0.1:port", push: "http://", pull: "http://"},
		"slash in it":    {remote: "http://agentname:hunter2x/more@127.0.0.1:1", push: "http://", pull: "http://"},
		"no scheme":      {remote: "agentname:hunter2x@127.0.0.1:1", push: "http://", pull: "http://"},
		"other scheme":   {remote: "agentname://hunter2x@127.0.0.1:1", push: "http://", pull: "http://"},
	} {
		t.Run(name, func(t *testing.T) {
			if c.host != "" {
				c.remote = login + strings.TrimSuffix(c.host, "/") + "/?key=s3cretq"
			}
			opts := Options{Remote: c.remote, Token: "t", Env: "local", ProjectDir: "/x/svc"}
			pushed, err := Push(context.Background(), st, opts)
			push := pushed.Message()
			if err != nil {
				push = err.Error()
			}
			pulled, err := Pull(context.Background(), openStore(t), opts)
			pull := pulled.Message()
			if err != nil {
				pull = err.Error()
			}
			for _, got := range []struct{ text, want string }{{push, c.push}, {pull, c.pull}} {
				if !strings.Contains(got.text, got.want) || !strings.Contains(got.text, strings.TrimSuffix(c.host, "/")) {
					t.Errorf("%q does not say %q of %q", got.text, got.want, c.host)
				}
				for _, secret := range []string{"agentname", "hunter2x", "s3cretq"} {
					if strings.Contains(got.text, secret) {
						t.Errorf("%q repeats %q", got.text, secret)
					}
				}
			}
		})
	}
}
