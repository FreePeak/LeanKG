package mcp

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/FreePeak/LeanKG/internal/memory"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// callMemoryTool runs one tool call through the MCP client and decodes the
// JSON answer.
func callMemoryTool(t *testing.T, session *mcp.ClientSession, tool string, args map[string]any) map[string]any {
	t.Helper()
	res, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		t.Fatalf("%s %v: %v", tool, args, err)
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(res.Content[0].(*mcp.TextContent).Text), &out); err != nil {
		t.Fatalf("decode %s result: %v", tool, err)
	}
	return out
}

// TestImportSessionRetainHonoursTopLevelScopeAndCursor pins that scope, cwd and
// retained_through_user_turn sent at the top level of import reach the
// session_retain command. They used to be dropped without a word, so
// scope:"global" wrote the per-project bank and the cursor was ignored.
func TestImportSessionRetainHonoursTopLevelScopeAndCursor(t *testing.T) {
	session, mem := newMemoryTestServer(t)

	out := callMemoryTool(t, session, "import", map[string]any{
		"action":                     "memory",
		"command":                    "session_retain",
		"session_id":                 "flat-1",
		"scope":                      "global",
		"retained_through_user_turn": 3,
		"args":                       map[string]any{"turns": []string{"a global note about pgvector"}},
	})
	if out["bank"] != memory.SharedBank {
		t.Fatalf("bank = %v, want %q: top-level scope:global was dropped (%v)", out["bank"], memory.SharedBank, out)
	}
	if out["retained_through_user_turn"] != float64(3) {
		t.Fatalf("retained_through_user_turn = %v, want 3: the top-level cursor was dropped (%v)", out["retained_through_user_turn"], out)
	}
	if n := bankRowCount(t, mem, memory.SharedBank); n != 1 {
		t.Fatalf("shared bank holds %d rows, want 1", n)
	}
}

// TestQuerySessionMemoryReadsMemoryScopes pins that session_recall and
// memories accept the memory scope values. They were refused with "unknown
// scope (valid: all, code, prod)", so a row written with scope:global could
// not be read back through the scope that wrote it.
func TestQuerySessionMemoryReadsMemoryScopes(t *testing.T) {
	session, _ := newMemoryTestServer(t)
	callMemoryTool(t, session, "import", map[string]any{
		"action": "memory", "command": "session_retain", "session_id": "s-scope",
		"args": map[string]any{"scope": "global", "turns": []string{"pgvector holds the shared vectors"}},
	})

	for _, command := range []string{"session_recall", "memories"} {
		for _, scope := range []string{"global", "per-project-tagged"} {
			out := callMemoryTool(t, session, "query", map[string]any{
				"action": "memory", "query": "pgvector",
				"args": map[string]any{"command": command, "scope": scope},
			})
			if out["count"] != float64(1) {
				t.Fatalf("%s scope=%s count = %v, want 1: %v", command, scope, out["count"], out)
			}
		}
		out := callMemoryTool(t, session, "query", map[string]any{
			"action": "memory", "query": "pgvector",
			"args": map[string]any{"command": command, "scope": "per-project"},
		})
		if out["count"] != float64(0) {
			t.Fatalf("%s scope=per-project count = %v, want 0 (the row is in the shared bank): %v", command, out["count"], out)
		}
	}
}

// TestQuerySessionRecallWithoutQueryReturnsRecentRows pins that session_recall
// with no query answers the same recent rows memories does. The server
// instructions tell a caller to call session_recall at session start, when
// there is nothing to search on, and it used to return count 0 over a bank
// that held rows.
func TestQuerySessionRecallWithoutQueryReturnsRecentRows(t *testing.T) {
	session, _ := newMemoryTestServer(t)
	callMemoryTool(t, session, "import", map[string]any{
		"action": "memory", "command": "session_retain", "session_id": "s-recent",
		"args": map[string]any{"turns": []string{"first note about pgvector", "second note about sqlite"}},
	})

	recall := callMemoryTool(t, session, "query", map[string]any{
		"action": "memory", "args": map[string]any{"command": "session_recall"},
	})
	if recall["count"] != float64(2) {
		t.Fatalf("session_recall without a query count = %v, want 2: %v", recall["count"], recall)
	}
	memories := callMemoryTool(t, session, "query", map[string]any{
		"action": "memory", "args": map[string]any{"command": "memories"},
	})
	if memories["count"] != recall["count"] {
		t.Fatalf("memories count = %v, session_recall count = %v, want them equal", memories["count"], recall["count"])
	}
}
