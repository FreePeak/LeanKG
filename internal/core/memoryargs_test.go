package core

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/memory"
	"github.com/FreePeak/LeanKG/internal/session"
)

// The import tool's advertised MCP input schema publishes the curation fields
// (content/old/new/text/file/insert_line) as TOP-LEVEL properties, so an agent
// following the schema sends them flat. The Engine read them only from
// req.Args, so a schema-shaped create reported {"command":"create","ok":true}
// and wrote an EMPTY file — a silent memory loss that only an xdev-session
// probe (an agent writing memory through the real tool) ever exercised.
func TestMemoryWriteFlatSchemaFieldsLandOnDisk(t *testing.T) {
	e, mem := newEngine(t)
	ctx := context.Background()

	out, err := e.Import(ctx, ImportRequest{
		Action:  "memory",
		Command: "create",
		Path:    "topics/flat.md",
		Content: "flat top-level content",
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if ok, _ := out["ok"].(bool); !ok {
		t.Fatalf("create did not report ok: %#v", out)
	}
	data, err := os.ReadFile(filepath.Join(mem.Root(), "topics", "flat.md"))
	if err != nil {
		t.Fatal(err)
	}
	if got := string(data); got != "flat top-level content" {
		t.Fatalf("file = %q, want %q (empty file = the silent-loss bug)", got, "flat top-level content")
	}

	// add/replace/remove carry `file` + `text` flat; str_replace carries old/new.
	for _, step := range []struct {
		req      ImportRequest
		file     string
		wantSubs []string
		absent   []string
	}{
		{
			req:      ImportRequest{Action: "memory", Command: "add", File: "MEMORY.md", Text: "- flat line"},
			file:     "MEMORY.md",
			wantSubs: []string{"- flat line"},
		},
		{
			req:      ImportRequest{Action: "memory", Command: "str_replace", Path: "topics/flat.md", Old: "flat", New: "flat-patched"},
			file:     "topics/flat.md",
			wantSubs: []string{"flat-patched"},
			absent:   []string{"flat top-level"},
		},
	} {
		if _, err := e.Import(ctx, step.req); err != nil {
			t.Fatalf("%s: %v", step.req.Command, err)
		}
		got, err := os.ReadFile(filepath.Join(mem.Root(), filepath.FromSlash(step.file)))
		if err != nil {
			t.Fatal(err)
		}
		for _, sub := range step.wantSubs {
			if !strings.Contains(string(got), sub) {
				t.Fatalf("%s: %s lacks %q: %q", step.req.Command, step.file, sub, got)
			}
		}
		for _, sub := range step.absent {
			if strings.Contains(string(got), sub) {
				t.Fatalf("%s: %s still carries %q: %q", step.req.Command, step.file, sub, got)
			}
		}
	}
}

// args-shaped callers must keep working, and an explicit args key wins over the
// flat one (never silently overridden).
func TestMemoryWriteArgsShapeStillWorksAndArgsWins(t *testing.T) {
	e, mem := newEngine(t)
	ctx := context.Background()

	if _, err := e.Import(ctx, ImportRequest{
		Action:  "memory",
		Command: "create",
		Path:    "topics/nested.md",
		Args:    map[string]any{"path": "topics/nested.md", "content": "nested content"},
	}); err != nil {
		t.Fatalf("args-shaped create: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(mem.Root(), "topics", "nested.md"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "nested content" {
		t.Fatalf("args-shaped write = %q, want %q", got, "nested content")
	}

	// Flat content + args content: args is the more explicit shape and wins.
	if _, err := e.Import(ctx, ImportRequest{
		Action:  "memory",
		Command: "create",
		Path:    "topics/precedence.md",
		Content: "flat loses",
		Args:    map[string]any{"content": "args wins"},
	}); err != nil {
		t.Fatalf("precedence create: %v", err)
	}
	got, err = os.ReadFile(filepath.Join(mem.Root(), "topics", "precedence.md"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "args wins" {
		t.Fatalf("precedence = %q, want %q (args must win over flat)", got, "args wins")
	}
}

// TestMemoryRenameTopLevelNewPath pins RS-06: the advertised schema puts
// new_path at the top level; it used to be dropped ("empty path").
func TestMemoryRenameTopLevelNewPath(t *testing.T) {
	e, _ := newEngine(t)
	if _, err := e.Import(context.Background(), ImportRequest{Action: "memory", Command: "create", Path: "topics/a.md", Content: "x"}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Import(context.Background(), ImportRequest{Action: "memory", Command: "rename", Path: "topics/a.md", NewPath: "topics/b.md"}); err != nil {
		t.Fatalf("rename with top-level new_path: %v", err)
	}
}

// TestMemoryViewAndSnapshotOverQuery pins RS-21: an MCP agent can read a
// memory file and the core snapshot through the query tool.
func TestMemoryViewAndSnapshotOverQuery(t *testing.T) {
	e, _ := newEngine(t)
	ctx := context.Background()
	if _, err := e.Import(ctx, ImportRequest{Action: "memory", Command: "create", Path: "topics/n.md", Content: "note body"}); err != nil {
		t.Fatal(err)
	}
	out, err := e.Query(ctx, QueryRequest{Action: "memory", Args: map[string]any{"command": "view", "path": "topics/n.md"}})
	if err != nil || out["content"] != "note body" {
		t.Fatalf("view: %v %v", out, err)
	}
	out, err = e.Query(ctx, QueryRequest{Action: "memory", Args: map[string]any{"command": "snapshot"}})
	if err != nil || out["command"] != "snapshot" {
		t.Fatalf("snapshot: %v %v", out, err)
	}
	if _, err := e.Query(ctx, QueryRequest{Action: "memory", Args: map[string]any{"command": "view", "path": "../../etc/hosts"}}); err == nil {
		t.Fatal("view escaped the memory root")
	}
}

// TestErrorsAndRefsAreProjectRelative pins RS-23: no client-facing error or
// session ref carries the server's absolute project path.
func TestErrorsAndRefsAreProjectRelative(t *testing.T) {
	e, _ := newEngine(t)
	proj := t.TempDir()
	e.projectDir = proj
	ctx := context.Background()
	_, err := e.Import(ctx, ImportRequest{Action: "memory", Command: "delete", Path: "topics/missing.md"})
	if err == nil {
		t.Fatal("deleting a missing memory file succeeded")
	}
	if root := e.projectRoot(); strings.Contains(err.Error(), root) || strings.Contains(err.Error(), proj) {
		t.Fatalf("error leaks the project path: %v", err)
	}
	out, err := e.Import(ctx, ImportRequest{Action: "session", Command: "offload",
		Args: map[string]any{"session_id": "s1", "node_id": "node-1", "payload": "p", "summary": "s"}})
	if err != nil {
		t.Fatal(err)
	}
	if p := out["offloaded"].(session.Ref).Path; filepath.IsAbs(p) {
		t.Fatalf("offload ref path is absolute: %s", p)
	}
}

// TestMemoryCreateReportsOverwrite: create still overwrites (memory-tool
// contract) but says so.
func TestMemoryCreateReportsOverwrite(t *testing.T) {
	e, _ := newEngine(t)
	ctx := context.Background()
	out, err := e.Import(ctx, ImportRequest{Action: "memory", Command: "create", Path: "topics/o.md", Content: "one"})
	if err != nil || out["overwrote"] != false {
		t.Fatalf("first create: %v %v", out, err)
	}
	out, err = e.Import(ctx, ImportRequest{Action: "memory", Command: "create", Path: "topics/o.md", Content: "two"})
	if err != nil || out["overwrote"] != true {
		t.Fatalf("second create must report overwrote=true: %v %v", out, err)
	}
}

// TestMemorySearchRefusesUnknownCommand pins the shape of the memory read
// surface: only the documented commands are accepted. Before this, the
// `default` arm of the query-tool switch treated ANY unknown command as
// `search`, so `command: "serch"` (a typo) returned an empty hit list instead
// of the mistake. Found while diagnosing a "search returns nothing" report
// that turned out to be a caller putting the term in args instead of `query`.
func TestMemorySearchRefusesUnknownCommand(t *testing.T) {
	e, _ := newEngine(t)
	out, err := e.Query(context.Background(), QueryRequest{
		Action: "memory",
		Query:  "anything",
		Args:   map[string]any{"command": "serch"},
	})
	if err == nil {
		t.Fatalf("unknown memory read command was accepted: %#v", out)
	}
	if !strings.Contains(err.Error(), "unknown memory read command") {
		t.Fatalf("err = %v, want it to name the read commands", err)
	}
	for _, want := range []string{"session_recall", "view", "snapshot", "search"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("err %q does not list %q", err, want)
		}
	}
}

// TestMemorySearchTakesTheTermFromQueryOrArgs pins the read path that made a
// live server look broken: the term rides the top-level `query`, matching the
// tool's own schema and the session_recall path, but an agent that nests it
// under args should still get results rather than a silent empty list.
func TestMemorySearchTakesTheTermFromQueryOrArgs(t *testing.T) {
	e, mem := newEngine(t)
	if err := mem.Create(context.Background(), "topics/probe.md", "zebra-unique-token lives here"); err != nil {
		t.Fatal(err)
	}
	for name, req := range map[string]QueryRequest{
		"top-level query": {Action: "memory", Query: "zebra-unique-token", Args: map[string]any{"command": "search"}},
		"args query":      {Action: "memory", Args: map[string]any{"command": "search", "query": "zebra-unique-token"}},
	} {
		out, err := e.Query(context.Background(), req)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if hits, _ := out["hits"].([]memory.Hit); len(hits) == 0 {
			t.Fatalf("%s: no hits for a term that exists", name)
		}
	}
}

// TestSessionRetainTagsThroughTheTool pins K2 at the tool boundary: the tag an
// agent sends on session_retain must reach the row. The tool used to accept
// tags nowhere in its schema and drop any tag a caller found anyway, so a
// tag-scoped recall could never match conversation-retained memory.
func TestSessionRetainTagsThroughTheTool(t *testing.T) {
	e, mem := newEngine(t)
	out, err := e.Import(context.Background(), ImportRequest{
		Action:  "memory",
		Command: "session_retain",
		Args: map[string]any{
			"session_id": "k2",
			"turns":      []any{"a tagged turn"},
			"tags":       []any{"project:leankg"},
		},
	})
	if err != nil {
		t.Fatalf("session_retain: %v", err)
	}
	if ok, _ := out["ok"].(bool); !ok {
		t.Fatalf("not ok: %#v", out)
	}
	var row memory.Entry
	data, err := os.ReadFile(filepath.Join(mem.Root(), "banks", out["bank"].(string)+".jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(strings.SplitN(strings.TrimSpace(string(data)), "\n", 2)[0]), &row); err != nil {
		t.Fatal(err)
	}
	if tags, _ := row.Metadata["tags"].([]any); len(tags) != 1 || tags[0] != "project:leankg" {
		t.Fatalf("tags = %#v, want [project:leankg] on the row", row.Metadata["tags"])
	}
}

// TestSessionRetainTagsAsCommaString accepts the other shape an agent sends:
// one comma-separated field instead of a list.
func TestSessionRetainTagsAsCommaString(t *testing.T) {
	e, mem := newEngine(t)
	out, err := e.Import(context.Background(), ImportRequest{
		Action:  "memory",
		Command: "session_retain",
		Args: map[string]any{
			"session_id": "k2b",
			"turns":      []any{"a tagged turn"},
			"tags":       "project:leankg, scope:local",
		},
	})
	if err != nil {
		t.Fatalf("session_retain: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(mem.Root(), "banks", out["bank"].(string)+".jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	var row memory.Entry
	if err := json.Unmarshal([]byte(strings.SplitN(strings.TrimSpace(string(data)), "\n", 2)[0]), &row); err != nil {
		t.Fatal(err)
	}
	if tags, _ := row.Metadata["tags"].([]any); len(tags) != 2 || tags[0] != "project:leankg" || tags[1] != "scope:local" {
		t.Fatalf("tags = %#v, want both tags split out of the string", row.Metadata["tags"])
	}
}

// A retain that omits retained_through_user_turn stores cursor 0, and every
// later batch for the session is then skipped as already covered. The cursor is
// what keeps a re-sent transcript idempotent, so the gate stays, but a caller
// that sends only NEW turns must be told why nothing was written instead of
// reading ok:true and losing the memory silently.
func TestSessionRetainSkipCarriesCursorWarning(t *testing.T) {
	e, _ := newEngine(t)
	ctx := context.Background()
	retain := func(turns []any, args map[string]any) map[string]any {
		t.Helper()
		merged := map[string]any{"session_id": "s1", "turns": turns}
		for k, v := range args {
			merged[k] = v
		}
		out, err := e.Import(ctx, ImportRequest{Action: "memory", Command: "session_retain", Args: merged})
		if err != nil {
			t.Fatalf("session_retain: %v", err)
		}
		return out
	}

	first := retain([]any{"first turn about kubernetes"}, nil)
	if first["written"] != 1 {
		t.Fatalf("first retain written = %v, want 1: %#v", first["written"], first)
	}
	if _, ok := first["warning"]; ok {
		t.Fatalf("a retain that wrote rows carries a warning: %#v", first)
	}

	skipped := retain([]any{"a new turn without a cursor"}, nil)
	if skipped["written"] != 0 || skipped["skipped"] != 1 {
		t.Fatalf("second retain = %#v, want written 0 skipped 1", skipped)
	}
	warning, _ := skipped["warning"].(string)
	for _, want := range []string{"retained_through_user_turn", "stored cursor 0", "supplied 0"} {
		if !strings.Contains(warning, want) {
			t.Fatalf("warning = %q, want it to contain %q (the skip is otherwise silent)", warning, want)
		}
	}

	appended := retain([]any{"a new turn with a cursor"}, map[string]any{"retained_through_user_turn": 1})
	if appended["written"] != 1 {
		t.Fatalf("retain with a larger cursor = %#v, want written 1", appended)
	}
	if _, ok := appended["warning"]; ok {
		t.Fatalf("a retain that wrote rows carries a warning: %#v", appended)
	}
}

// scope, cwd and retained_through_user_turn at the top level of import fold into
// args, and an explicit args value still wins over the flat one.
func TestImportFlatScopeCwdAndCursorFoldIntoArgs(t *testing.T) {
	cursor := 5
	folded := ImportRequest{
		Action: "memory", Command: "session_retain",
		Scope: "global", Cwd: "/work/example-repo-a", RetainedThroughUserTurn: &cursor,
		Args: map[string]any{"cwd": "/work/example-repo-b"},
	}.withFlatArgs()
	if folded.Args["scope"] != "global" || folded.Args["retained_through_user_turn"] != 5 {
		t.Fatalf("flat scope/cursor not folded into args: %#v", folded.Args)
	}
	if folded.Args["cwd"] != "/work/example-repo-b" {
		t.Fatalf("args.cwd = %v, want the explicit args value to win", folded.Args["cwd"])
	}
}
