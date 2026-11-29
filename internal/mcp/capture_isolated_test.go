package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/ccmemory"
	"github.com/FreePeak/LeanKG/internal/core"
	"github.com/FreePeak/LeanKG/internal/memory"
	"github.com/FreePeak/LeanKG/internal/memory/reserved"
	"github.com/FreePeak/LeanKG/internal/sessionlink/claudecode"
	"github.com/FreePeak/LeanKG/internal/telemetry"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	isolatedMCPCanary = "CANARY-isolated-mcp-7a20"
	excludeFileEnvVar = "LEANKG_MEMORY_EXCLUDE_FILE"
	recallArgsCentral = `{"action":"memory","query":"deploys","project":"` + placeholderRepoDir + `","args":{"command":"agent_recall","scope":"all"}}`
)

// seedIsolatedRecall marks placeholderRepoDir isolated, writes one memory that
// carries isolatedMCPCanary for it under home, and syncs it, so its rows land in
// the project's own cci- bank.
func seedIsolatedRecall(t *testing.T, home string) {
	t.Helper()
	exclude := filepath.Join(home, "memory-exclude")
	if err := os.WriteFile(exclude, []byte("isolate "+placeholderRepoDir+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv(excludeFileEnvVar, exclude)
	ctx := context.Background()
	projects := claudecode.ProjectsRoot(home)
	memDir := filepath.Join(projects, claudecode.Slug(placeholderRepoDir), "memory")
	if err := os.MkdirAll(memDir, 0o755); err != nil {
		t.Fatal(err)
	}
	body := "---\nname: Isolated freeze\ndescription: Private freeze.\nmetadata:\n  type: project\n---\nNo deploys during audits. " + isolatedMCPCanary + "\n"
	if err := os.WriteFile(filepath.Join(memDir, "freeze.md"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	mem, err := memory.Open(ctx, home, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { mem.Close() })
	if _, err := ccmemory.Sync(ctx, mem, ccmemory.SyncOptions{Projects: projects, CentralRoot: memory.GlobalRoot(home)}); err != nil {
		t.Fatalf("sync: %v", err)
	}
}

// agentRecallThroughChain runs one agent_recall call through the capture chain
// and returns the answer text.
func agentRecallThroughChain(t *testing.T, srv *Server, args string) string {
	t.Helper()
	req := &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Name: core.ToolQuery, Arguments: json.RawMessage(args)}}
	res, err := directChain(srv)(context.Background(), "tools/call", req)
	if err != nil {
		t.Fatalf("agent_recall: %v", err)
	}
	return res.(*mcp.CallToolResult).Content[0].(*mcp.TextContent).Text
}

// ledgerBytes returns the raw bytes of a closed telemetry ledger, WAL included.
func ledgerBytes(t *testing.T, path string) []byte {
	t.Helper()
	var all []byte
	for _, p := range []string{path, path + "-wal"} {
		b, err := os.ReadFile(p)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
		all = append(all, b...)
	}
	return all
}

// TestCaptureBodiesStoresOnlyMarkerForIsolatedRecall runs a real agent_recall
// that reads the caller's isolated bank, records it at level Bodies into a real
// telemetry ledger, and checks the raw ledger bytes.
func TestCaptureBodiesStoresOnlyMarkerForIsolatedRecall(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	seedIsolatedRecall(t, home)

	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "telemetry.db")
	st, err := telemetry.OpenSQLite(ctx, path, false)
	if err != nil {
		t.Fatal(err)
	}
	rec := telemetry.NewRecorder(ctx, st, telemetry.Bodies, telemetry.DefaultMaxBodyBytes)
	srv := newAgentRecallServer(t, home)
	srv.SetRecorder(rec)

	answer := agentRecallThroughChain(t, srv, recallArgsCentral)
	if !strings.Contains(answer, isolatedMCPCanary) {
		t.Fatalf("precondition: agent_recall did not return the isolated canary: %s", answer)
	}
	var reply struct {
		Banks []string `json:"banks"`
	}
	if err := json.Unmarshal([]byte(answer), &reply); err != nil {
		t.Fatalf("answer is not JSON: %v", err)
	}
	needles := []string{isolatedMCPCanary}
	for _, b := range reply.Banks {
		if strings.HasPrefix(b, memory.ReservedBankPrefix) {
			needles = append(needles, b)
		}
	}
	if len(needles) < 2 {
		t.Fatalf("precondition: answer names no isolated bank: %s", answer)
	}
	if err := rec.Close(); err != nil {
		t.Fatal(err)
	}

	raw := ledgerBytes(t, path)
	for _, needle := range needles {
		if bytes.Contains(raw, []byte(needle)) {
			t.Errorf("telemetry.db stores %q, want only the marker", needle)
		}
	}
	if !bytes.Contains(raw, []byte(reserved.BodyRedaction)) {
		t.Errorf("telemetry.db holds no marker")
	}

	ro, err := telemetry.OpenSQLite(ctx, path, true)
	if err != nil {
		t.Fatal(err)
	}
	defer ro.Close()
	calls, err := ro.Calls(ctx, telemetry.CallFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(calls) != 1 {
		t.Fatalf("want one stored call, got %d", len(calls))
	}
	if calls[0].BodyRedacted != reserved.BodyRedaction {
		t.Errorf("BodyRedacted = %q, want the marker", calls[0].BodyRedacted)
	}
}

// TestCaptureBodiesStoresNormalRecallUnchanged: a recall that reads no isolated
// bank is recorded exactly as the response and the request were.
func TestCaptureBodiesStoresNormalRecallUnchanged(t *testing.T) {
	srv := agentRecallSetup(t)
	rec := &fakeRec{level: telemetry.Bodies}
	srv.SetRecorder(rec)

	answer := agentRecallThroughChain(t, srv, recallArgsCentral)
	if !strings.Contains(answer, "Release freeze") || strings.Contains(answer, memory.ReservedBankPrefix) {
		t.Fatalf("precondition: want a central-only answer, got: %s", answer)
	}
	ev := rec.byMethod("tools/call")[0]
	if ev.BodyRedacted != answer {
		t.Errorf("BodyRedacted = %q, want the response unchanged", ev.BodyRedacted)
	}
	if ev.ArgsRedacted != recallArgsCentral {
		t.Errorf("ArgsRedacted = %q, want the request unchanged", ev.ArgsRedacted)
	}
}

// TestCaptureBodiesRedactsReservedBankInRequestArgs: a reserved bank name sent
// in the request is stored as the marker, and the metadata of the row stays.
// It checks the stored row: the writer does the redaction, not the capture path.
func TestCaptureBodiesRedactsReservedBankInRequestArgs(t *testing.T) {
	engine, _ := newCaptureEngine(t)
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "telemetry.db")
	st, err := telemetry.OpenSQLite(ctx, path, false)
	if err != nil {
		t.Fatal(err)
	}
	rec := telemetry.NewRecorder(ctx, st, telemetry.Bodies, telemetry.DefaultMaxBodyBytes)
	srv := New(engine)
	srv.SetRecorder(rec)

	args := `{"query":"Foo","action":"exact","bank":"CCI-P-0123456789abcdef"}`
	_ = directCall(t, srv, ctx, core.ToolQuery, args)
	if err := rec.Close(); err != nil {
		t.Fatal(err)
	}
	ro, err := telemetry.OpenSQLite(ctx, path, true)
	if err != nil {
		t.Fatal(err)
	}
	defer ro.Close()
	calls, err := ro.Calls(ctx, telemetry.CallFilter{Tool: core.ToolQuery})
	if err != nil || len(calls) != 1 {
		t.Fatalf("want one stored query call, got %d err=%v", len(calls), err)
	}
	ev := calls[0]
	if ev.ArgsRedacted != reserved.BodyRedaction {
		t.Errorf("ArgsRedacted = %q, want the marker", ev.ArgsRedacted)
	}
	if ev.ArgsHash == "" || ev.ArgKeys != "action,bank,query" || ev.Action != "exact" {
		t.Errorf("metadata lost: hash=%q keys=%q action=%q", ev.ArgsHash, ev.ArgKeys, ev.Action)
	}
}
