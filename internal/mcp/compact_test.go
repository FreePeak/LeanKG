package mcp

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/core"
	"github.com/FreePeak/LeanKG/internal/memory"
	"github.com/FreePeak/LeanKG/internal/store"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// indexedSession serves a small indexed Go module over the in-memory transport.
func indexedSession(t *testing.T) *mcp.ClientSession {
	t.Helper()
	dir := t.TempDir()
	for rel, src := range map[string]string{
		"go.mod": "module ex\n\ngo 1.24\n",
		"a/a.go": "package a\n\ntype Engine struct{}\n\n// IndexDir walks a directory.\nfunc (e *Engine) IndexDir() {\n\t_ = \"" + strings.Repeat("x", 300) + "\"\n}\n",
		"b/b.go": "package b\n\nimport \"ex/a\"\n\nfunc useEngine(e *a.Engine) {\n\te.IndexDir()\n}\n",
	} {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	st, err := store.OpenBackend(ctx, store.OpenOptions{DBPath: filepath.Join(t.TempDir(), "leankg.db"), Mode: store.RW})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	mem, err := memory.Open(ctx, t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	engine := core.New(st, core.Options{Memory: mem, ProjectDir: dir})
	t.Cleanup(engine.Close)
	session := connectTo(t, New(engine))
	callText(t, session, "import", map[string]any{"action": "repo", "path": "."})
	return session
}

// callText is the text content of one tool call.
func callText(t *testing.T, session *mcp.ClientSession, tool string, args map[string]any) string {
	t.Helper()
	res, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		t.Fatal(err)
	}
	text := res.Content[0].(*mcp.TextContent).Text
	if res.IsError {
		t.Fatalf("%s %v: %s", tool, args, text)
	}
	return text
}

// The query tool answers search, relations and context in the compact form;
// format=json is the full structure.
func TestQueryAnswersCompactByDefault(t *testing.T) {
	session := indexedSession(t)
	for _, tc := range []struct {
		args map[string]any
		want []string
	}{
		{map[string]any{"query": "IndexDir"}, []string{"a/a.go:6 IndexDir | func (e *Engine) IndexDir() {\n"}},
		{map[string]any{"query": "Engine.IndexDir", "action": "callers"},
			[]string{"b/b.go:6 useEngine calls d1 | e.IndexDir()\n", "-- callers of a/a.go::Engine.IndexDir: 1, complete; index fresh; every indexed file naming it checked, tests included\n"}},
		{map[string]any{"query": "b.useEngine", "action": "callees"}, []string{"a/a.go:6 Engine.IndexDir calls d1 @6\n"}},
		{map[string]any{"query": "Engine.IndexDir", "action": "impact"}, []string{"b/b.go:5 useEngine\n"}},
		{map[string]any{"query": "Engine.IndexDir", "action": "context"},
			[]string{"a/a.go:6 a/a.go::Engine.IndexDir method", "<- calls: b/b.go::useEngine\n"}},
	} {
		got := callText(t, session, "query", tc.args)
		for _, want := range tc.want {
			if !strings.Contains(got, want) {
				t.Errorf("%v: missing %q in:\n%s", tc.args, want, got)
			}
		}
		full := map[string]any{"format": "json"}
		for k, v := range tc.args {
			full[k] = v
		}
		var doc map[string]any
		if text := callText(t, session, "query", full); json.Unmarshal([]byte(text), &doc) != nil {
			t.Errorf("%v: format=json is not JSON:\n%s", tc.args, text)
		}
	}
}

// Embedding advice is for a server that has an embedder.
func TestNoEmbeddingAdviceWithoutAnEmbedder(t *testing.T) {
	session := indexedSession(t)
	texts := []string{session.InitializeResult().Instructions}
	for _, args := range []map[string]any{{"query": "Qqqzzz"}, {"query": "Qqqzzz", "format": "json"}, {"query": "Qqqzzz", "action": "exact", "format": "json"}} {
		texts = append(texts, callText(t, session, "query", args))
	}
	for _, text := range texts {
		if strings.Contains(text, "leankg-embed") {
			t.Errorf("advises embedding: %s", text)
		}
	}
}

// status and the query tool's schema name the version of the input and output
// contract.
func TestContractVersionIsStated(t *testing.T) {
	session := newTestServer(t)
	var status map[string]any
	if err := json.Unmarshal([]byte(callText(t, session, "status", map[string]any{})), &status); err != nil || status["contract"] != float64(core.ContractVersion) {
		t.Errorf("status contract = %v (%v)", status["contract"], err)
	}
	res, err := session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range res.Tools {
		if tool.Name == core.ToolQuery {
			if schema, _ := tool.InputSchema.(map[string]any); schema["x-contract"] != float64(core.ContractVersion) {
				t.Errorf("query schema x-contract = %v", schema["x-contract"])
			}
		}
	}
}
