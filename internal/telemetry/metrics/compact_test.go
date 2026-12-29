package metrics

// The recorded compact answer must be judged as the recorded JSON answer is.
// Every answer here is made by the engine and recorded by the MCP server.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/FreePeak/LeanKG/internal/core"
	leankgmcp "github.com/FreePeak/LeanKG/internal/mcp"
	"github.com/FreePeak/LeanKG/internal/store"
	"github.com/FreePeak/LeanKG/internal/telemetry"
	"github.com/FreePeak/LeanKG/internal/telemetry/report"
)

type captured struct {
	mu    sync.Mutex
	calls []telemetry.CallEvent
}

func (r *captured) Level() telemetry.Level             { return telemetry.Bodies }
func (r *captured) SetLevel(telemetry.Level) error     { return nil }
func (r *captured) RecordMemory(telemetry.MemoryEvent) {}
func (r *captured) Close() error                       { return nil }
func (r *captured) RecordCall(c telemetry.CallEvent) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if IsLookup(c) {
		r.calls = append(r.calls, c)
	}
}

// agent indexes files into a git project and returns a function that asks the
// MCP query tool and gives back the row it recorded.
func agent(t *testing.T, files map[string]string) (string, func(args map[string]any) telemetry.CallEvent) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("LEANKG_HOME", t.TempDir())
	ctx := context.Background()
	dir := t.TempDir()
	write(t, dir, files)
	write(t, dir, map[string]string{".gitignore": ".leankg/\n"})
	for _, args := range [][]string{{"init", "-q"}, {"add", "-A"}, {"-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "-q", "-m", "fixture"}} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	st, err := store.OpenBackend(ctx, store.OpenOptions{DBPath: filepath.Join(dir, ".leankg", "leankg.db"), Mode: store.RW})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	eng := core.New(st, core.Options{ProjectDir: dir})
	if _, err := eng.Import(ctx, core.ImportRequest{Action: "repo", Path: dir}); err != nil {
		t.Fatal(err)
	}
	rec := &captured{}
	srv := leankgmcp.New(eng)
	srv.SetRecorder(rec)
	hs := httptest.NewServer(srv.HTTPHandler())
	t.Cleanup(hs.Close)
	session, err := mcp.NewClient(&mcp.Implementation{Name: "claude-code", Version: "1"}, nil).
		Connect(ctx, &mcp.StreamableClientTransport{Endpoint: hs.URL}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return dir, func(args map[string]any) telemetry.CallEvent {
		t.Helper()
		res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "query", Arguments: args})
		if err != nil || res.IsError {
			t.Fatalf("query %v: %v %+v", args, err, res)
		}
		rec.mu.Lock()
		defer rec.mu.Unlock()
		return rec.calls[len(rec.calls)-1]
	}
}

func write(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func shop() map[string]string {
	var fan strings.Builder
	fan.WriteString("package orders\n\nfunc Hub() {}\n")
	for i := range 60 {
		fmt.Fprintf(&fan, "\nfunc C%02d() { Hub() }\n", i)
	}
	files := map[string]string{
		"go.mod":                 "module demo/shop\n\ngo 1.22\n",
		"orders/parse.go":        "package orders\n\n// ParseOrder reads a synthetic order.\nfunc ParseOrder(b []byte) string { return decode(b) }\n\nfunc decode(b []byte) string { return string(b) }\n\nfunc Lonely() {}\n",
		"orders/handler.go":      "package orders\n\nfunc Create(b []byte) string { return ParseOrder(b) }\n",
		"orders/handler_test.go": "package orders\n\nimport \"testing\"\n\nfunc TestParse(t *testing.T) { ParseOrder(nil) }\n",
		"orders/fan.go":          fan.String(),
		"orders/walk.go":         "package orders\n\nfunc Step() {}\n\nfunc Walk() {\n\tStep()\n\tStep()\n}\n",
		"pot/pot.go":             "package pot\n\ntype Pot struct{}\n\nfunc (Pot) Stir() {}\n\nfunc a(p Pot) { p.Stir() }\n\nfunc b(p Pot) { p.Stir() }\n\nfunc c() { pick().Stir() }\n",
		"zed/zed.go":             "package zed\n\ntype Zed struct{}\n\nfunc (Zed) Stir() {}\n",
		"orders/box.go":          "package orders\n\ntype Box struct{}\n\nfunc (Box) Unwrap() {}\n\nfunc direct(b Box) { b.Unwrap() }\n\nfunc blind() { pick().Unwrap() }\n",
	}
	for _, p := range []string{"a", "b"} {
		files[p+"/twin.go"] = "package " + p + "\n\nfunc Twin() {}\n\nfunc use() { Twin() }\n"
	}
	for _, p := range []string{"c", "d", "e", "f"} {
		files[p+"/many.go"] = "package " + p + "\n\nfunc Many() {}\n"
	}
	return files
}

// readBoth is what one recorded row says and its verdict.
func readBoth(c telemetry.CallEvent) (answer, string) {
	a := readAnswer(c)
	v, _ := verdict(c, a, report.NextStep{Kind: report.NextUnknown})
	return a, v
}

func TestAPossibleRowIsNoCallerWithOrWithoutADeclarationName(t *testing.T) {
	for _, row := range []string{"a.ts:3", "a.ts:3 outer > inner"} {
		body := row + " possible | x.m()\n-- callers of a.ts::C.m: 0, possible=1; index fresh\n"
		got := readCompact(answer{}, "callers", body)
		if !got.open || len(got.sites) != 0 {
			t.Errorf("%q: open=%v sites=%v", row, got.open, got.sites)
		}
	}
}

func TestCompactAnswerIsJudgedAsTheJSONAnswer(t *testing.T) {
	dir, ask := agent(t, shop())
	// What each answer says of its own completeness; "" claims nothing.
	marks := map[string]string{
		"complete callers": "complete", "cut callers": "partial", "possible sites": "partial",
		"no caller": "complete", "complete callees": "complete", "callees called twice": "complete",
		"grouped callees": "complete", "uncommitted": "not_verified",
	}
	check := func(name string, args map[string]any) {
		t.Helper()
		compact := ask(args)
		asJSON := map[string]any{"format": "json"}
		for k, v := range args {
			asJSON[k] = v
		}
		full := ask(asJSON)
		if strings.HasPrefix(compact.BodyRedacted, "{") || !strings.HasPrefix(full.BodyRedacted, "{") {
			t.Fatalf("%s: forms %q / %q", name, compact.BodyRedacted, full.BodyRedacted)
		}
		got, gv := readBoth(compact)
		// The structured form carries no state: it may claim less, never more.
		weaker := full.AnswerMark == "" || full.AnswerMark == telemetry.MarkNotVerified
		if compact.AnswerMark != marks[name] || !weaker {
			t.Errorf("%s: mark %q, JSON %q, want %q\n%s", name, compact.AnswerMark, full.AnswerMark, marks[name], compact.BodyRedacted)
		}
		// REST, RPC and the web API wrap the same text.
		wrapped := compact
		raw, err := json.Marshal(map[string]any{"text": compact.BodyRedacted})
		if err != nil {
			t.Fatal(err)
		}
		wrapped.BodyRedacted = string(raw)
		if w := readAnswer(wrapped); !reflect.DeepEqual(w, got) {
			t.Errorf("%s wrapped: %+v, want %+v", name, w, got)
		}
		// A body cut at the capture cap lost its state line: nothing is read.
		capped := compact
		capped.BodyRedacted = telemetry.Cap(compact.BodyRedacted, len(compact.BodyRedacted)-1)
		if a := readAnswer(capped); a.known || len(a.sites) != 0 {
			t.Errorf("%s capped: %+v", name, a)
		}
		want, wv := readBoth(full)
		// The same question at level metadata, both forms.
		metaC, metaJ := compact, full
		metaC.BodyRedacted, metaJ.BodyRedacted = "", ""
		_, mc := readBoth(metaC)
		if _, mj := readBoth(metaJ); mj == report.VerdictFull && mc != mj {
			t.Errorf("%s at metadata: %s, JSON %s", name, mc, mj)
		}
		if wv == report.VerdictFull && gv != wv || got.unresolved != want.unresolved || got.incomplete != want.incomplete || got.open != want.open || got.stale != want.stale {
			t.Errorf("%s: verdict %s unresolved=%v incomplete=%v open=%v stale=%v, JSON %s %v %v %v %v\n%s", name,
				gv, got.unresolved, got.incomplete, got.open, got.stale, wv, want.unresolved, want.incomplete, want.open, want.stale, compact.BodyRedacted)
		}
		// A callees row names the callee's file, its "@" lines the call sites;
		// the JSON answer names the files of the sites only.
		if args["action"] == "callees" {
			got.files = want.files
		}
		if args["action"] == "callers" || args["action"] == "callees" {
			slices.SortFunc(got.sites, comparePlace)
			slices.SortFunc(want.sites, comparePlace)
			if !slices.Equal(got.sites, want.sites) || got.count != want.count || got.unit != want.unit || got.relation != want.relation || !slices.Equal(got.files, want.files) {
				t.Errorf("%s: sites %v %d %s %v %v, JSON %v %d %s %v %v\n%s", name,
					got.sites, got.count, got.unit, got.relation, got.files, want.sites, want.count, want.unit, want.relation, want.files, compact.BodyRedacted)
			}
		}
	}
	check("complete callers", map[string]any{"action": "callers", "query": "ParseOrder"})
	check("cut callers", map[string]any{"action": "callers", "query": "Hub", "limit": 5})
	check("possible sites", map[string]any{"action": "callers", "query": "Box.Unwrap"})
	check("no caller", map[string]any{"action": "callers", "query": "Lonely"})
	check("unknown symbol", map[string]any{"action": "callers", "query": "NoSuchThing"})
	check("complete callees", map[string]any{"action": "callees", "query": "Create"})
	check("callees called twice", map[string]any{"action": "callees", "query": "Walk"})
	check("grouped callees", map[string]any{"action": "callees", "query": "use"})
	check("search", map[string]any{"action": "exact", "query": "ParseOrder"})
	check("search, nothing", map[string]any{"action": "exact", "query": "NoSuchThing"})

	// Impact lists elements; its rows are not named in the JSON form's way.
	c := ask(map[string]any{"action": "impact", "query": "ParseOrder"})
	a, v := readBoth(c)
	if v != report.VerdictFull || !a.relation || !slices.Contains(a.files, "orders/handler.go") || a.count != 2 {
		t.Errorf("impact: %s %+v\n%s", v, a, c.BodyRedacted)
	}
	// The rows of one file name it once.
	c = ask(map[string]any{"action": "impact", "query": "Hub"})
	a, v = readBoth(c)
	if v != report.VerdictFull || a.count != 60 || !slices.Equal(a.files, []string{"orders/fan.go"}) || !strings.Contains(c.BodyRedacted, "\n:") {
		t.Errorf("short impact rows: %s %+v\n%s", v, a, c.BodyRedacted)
	}
	// A cut by the budget still says how many call sites there are.
	c = ask(map[string]any{"action": "callers", "query": "Hub", "args": map[string]any{"token_budget": 150}})
	a, v = readBoth(c)
	if v != report.VerdictPartial || a.count != 60 || len(a.sites) >= 60 {
		t.Errorf("budget cut: %s %+v\n%s", v, a, c.BodyRedacted)
	}
	// The cuts of a context are listed with ";", before what is open.
	c = ask(map[string]any{"action": "context", "query": "Stir", "limit": 1})
	if a, _ = readBoth(c); !a.incomplete || !a.open {
		t.Errorf("context cut twice: %+v\n%q", a, c.BodyRedacted)
	}
	// Two symbols of one name are each answered; four get the candidates.
	c = ask(map[string]any{"action": "callers", "query": "Twin"})
	a, _ = readBoth(c)
	if !a.known || len(a.sites) != 2 || a.count != 2 {
		t.Errorf("groups: %+v\n%s", a, c.BodyRedacted)
	}
	c = ask(map[string]any{"action": "callers", "query": "Many"})
	a, v = readBoth(c)
	if v != report.VerdictPartial || a.count != 4 || a.unit != "candidates" || len(a.sites) != 0 {
		t.Errorf("ambiguous: %s %+v\n%s", v, a, c.BodyRedacted)
	}

	// An uncommitted call leaves the index behind the working folder.
	write(t, dir, map[string]string{"orders/late.go": "package orders\n\nfunc Late() { ParseOrder(nil) }\n"})
	time.Sleep(3100 * time.Millisecond) // one git status answers for 3 s
	check("uncommitted", map[string]any{"action": "callers", "query": "ParseOrder"})
}

// A tree git could not check is stale, and "not verified" beside it opens no
// question.
func TestReadCompactUncheckedIndex(t *testing.T) {
	for body, action := range map[string]string{
		"a/a.go:3 one\n-- callers of a/x.go::T: 1, not verified; index unchecked, git status failed\n": "callers",
		"a/a.go:3 one\n-- not verified; index unchecked, git status took over 1 s\n":                   "search",
		"-- not found: Widget; index unchecked, git status failed\n":                                   "callers",
	} {
		if a := readCompact(answer{}, action, body); !a.stale || a.open || a.incomplete {
			t.Errorf("%q: stale=%v open=%v incomplete=%v", body, a.stale, a.open, a.incomplete)
		}
	}
}

// Lines the fixture cannot produce: a row with no line, and a name lookup that
// stopped before it had every candidate.
func TestReadCompactRareLines(t *testing.T) {
	a := readCompact(answer{}, "impact", "a/a.go:3 one\nb/b.go two\nc/c.go three references d2 ?name\n-- impact of a/x.go::T: 3, complete; index fresh\n")
	if want := []string{"a/a.go", "b/b.go", "c/c.go"}; !slices.Equal(a.files, want) {
		t.Errorf("files = %v", a.files)
	}
	a = readCompact(answer{}, "callers", "ambiguous: at least 21 symbols match x; pass one as query:\n-- callers of x: cut (name lookup), not verified; index fresh\n")
	if !a.ambiguous || a.count != 21 {
		t.Errorf("ambiguous = %+v", a)
	}
}

func comparePlace(a, b Place) int {
	if d := strings.Compare(a.Path, b.Path); d != 0 {
		return d
	}
	return a.Line - b.Line
}

// A path may hold a space; the source line under a row is no row of its own.
func TestReadCompactPathWithASpace(t *testing.T) {
	got := readCompact(answer{}, "callers", "my dir/a.go:3,9 Use calls d1 | f()\n  :9 | f()\n-- callers of my dir/b.go::f: 1, complete; index fresh\n")
	want := []Place{{Path: "my dir/a.go", Line: 3}, {Path: "my dir/a.go", Line: 9}}
	if !slices.Equal(got.sites, want) || !slices.Equal(got.files, []string{"my dir/a.go"}) {
		t.Errorf("sites %v files %v, want %v", got.sites, got.files, want)
	}
}

// The footer of a path says what the answer holds, like the others.
func TestReadCompactPathFooter(t *testing.T) {
	a := readCompact(answer{}, "path", "a/a.go:3 one -> two | two()\n-- path of a/a.go::one to a/a.go::two: 1 hop, complete; index dirty\n")
	if !a.stale {
		t.Errorf("a path footer over a changed tree is stale: %+v", a)
	}
}

// The lines under the rows of a search are no rows of their own.
func TestReadCompactSkipsTheLinesUnderASearchRow(t *testing.T) {
	a := readCompact(answer{}, "search", "a/a.go:3 one | func one() {\n  :5 | two()\n  calls: two, T.three +2 more\nb/b.go:1 two | func two() {}\n")
	if !a.known || a.count != 2 || !slices.Equal(a.files, []string{"a/a.go", "b/b.go"}) {
		t.Errorf("known %v count %d files %v", a.known, a.count, a.files)
	}
}

// Over HTTP an agent says its name at initialize: the User-Agent of its HTTP
// library must not turn it into a script.
func TestHTTPClientIsNamedByWhatItSaidAtInitialize(t *testing.T) {
	_, ask := agent(t, map[string]string{"go.mod": "module demo/x\n\ngo 1.22\n", "a/a.go": "package a\n\nfunc A() {}\n"})
	if c := ask(map[string]any{"action": "callers", "query": "A"}); c.ClientName != "claude-code" {
		t.Errorf("client %q over %s, want claude-code", c.ClientName, c.Transport)
	}
}
