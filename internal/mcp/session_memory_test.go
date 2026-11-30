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
