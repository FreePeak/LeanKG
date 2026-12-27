package telemetry

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/memory/reserved"
)

const (
	isolatedWriterCanary = "CANARY-isolated-writer-5d1e"
	isolatedWriterBank   = "cci-p-0123456789abcdef"
)

// ledgerRaw returns the raw bytes of a closed telemetry ledger, WAL included.
func ledgerRaw(t *testing.T, path string) []byte {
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

// TestRecorderBodiesStoresOnlyMarkerForReservedBank: a reserved bank anywhere
// in a stored body (args, response, error text, or an rpc-built body) is stored
// as the marker, and neither the canary nor the bank name reaches the ledger.
func TestRecorderBodiesStoresOnlyMarkerForReservedBank(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "telemetry.db")
	st, err := OpenSQLite(ctx, path, false)
	if err != nil {
		t.Fatal(err)
	}
	rec := NewRecorder(ctx, st, Bodies, 1024)
	rec.RecordCall(CallEvent{Tool: "response", BodyRedacted: `{"banks":["` + isolatedWriterBank + `"],"content":"` + isolatedWriterCanary + `"}`})
	rec.RecordCall(CallEvent{Tool: "args", ArgsRedacted: `{"bank":"CCI-P-0123456789abcdef","query":"` + isolatedWriterCanary + `"}`})
	rec.RecordCall(CallEvent{Tool: "error", BodyRedacted: "no bank " + isolatedWriterBank + ": " + isolatedWriterCanary})
	// The rpc capture path builds its bodies as Cap(Redact(...)) before RecordCall
	// (internal/rpc/capture.go:106-107); the writer must still cover them.
	rpcArgs := `{"bank":"` + isolatedWriterBank + `"}`
	rpcBody := `{"banks":["` + isolatedWriterBank + `"],"content":"` + isolatedWriterCanary + `"}`
	rec.RecordCall(CallEvent{
		Tool:         "rpc",
		ArgsRedacted: Cap(Redact(rpcArgs), DefaultMaxBodyBytes),
		BodyRedacted: Cap(Redact(rpcBody), DefaultMaxBodyBytes),
	})
	// A memory write carries the text in its arguments, and only its answer
	// names the isolated bank.
	rec.RecordCall(CallEvent{Tool: "write",
		ArgsRedacted: `{"content":"` + isolatedWriterCanary + `"}`,
		BodyRedacted: `{"bank":"` + isolatedWriterBank + `"}`,
	})
	if err := rec.Close(); err != nil {
		t.Fatal(err)
	}

	raw := ledgerRaw(t, path)
	if bytes.Contains(raw, []byte(isolatedWriterCanary)) {
		t.Errorf("ledger stores the canary %q, want only the marker", isolatedWriterCanary)
	}
	if bytes.Contains(bytes.ToLower(raw), []byte(isolatedWriterBank)) {
		t.Errorf("ledger stores the reserved bank %q, want only the marker", isolatedWriterBank)
	}

	calls, err := reopenRO(t, st).Calls(ctx, CallFilter{})
	if err != nil {
		t.Fatal(err)
	}
	const marker = reserved.BodyRedaction
	want := map[string][2]string{ // tool: {ArgsRedacted, BodyRedacted}
		"response": {"", marker},
		"args":     {marker, ""},
		"write":    {marker, marker},
		"error":    {"", marker},
		"rpc":      {marker, marker},
	}
	if len(calls) != len(want) {
		t.Fatalf("stored %d calls, want %d", len(calls), len(want))
	}
	for _, c := range calls {
		w, ok := want[c.Tool]
		if !ok {
			t.Fatalf("unexpected stored tool %q", c.Tool)
		}
		if c.ArgsRedacted != w[0] || c.BodyRedacted != w[1] {
			t.Errorf("%s: stored args=%q body=%q, want args=%q body=%q",
				c.Tool, c.ArgsRedacted, c.BodyRedacted, w[0], w[1])
		}
	}
}

// TestRecorderBodiesKeepsNormalEventUnchanged: a body that names no reserved
// bank is stored exactly as recorded.
func TestRecorderBodiesKeepsNormalEventUnchanged(t *testing.T) {
	ctx := context.Background()
	st := openTestLedger(t)
	rec := NewRecorder(ctx, st, Bodies, 1024)
	rec.RecordCall(CallEvent{Tool: "query", ArgsRedacted: `{"query":"plain"}`, BodyRedacted: "plain note"})
	if err := rec.Close(); err != nil {
		t.Fatal(err)
	}
	calls, err := reopenRO(t, st).Calls(ctx, CallFilter{})
	if err != nil || len(calls) != 1 {
		t.Fatalf("calls = %d err=%v", len(calls), err)
	}
	if calls[0].ArgsRedacted != `{"query":"plain"}` || calls[0].BodyRedacted != "plain note" {
		t.Fatalf("normal bodies changed: args=%q body=%q", calls[0].ArgsRedacted, calls[0].BodyRedacted)
	}
}

// The text of a memory write is never stored, whatever the call's outcome.
func TestRecorderBodiesMasksMemoryWriteText(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "telemetry.db")
	st, err := OpenSQLite(ctx, path, false)
	if err != nil {
		t.Fatal(err)
	}
	rec := NewRecorder(ctx, st, Bodies, 1024)
	const canary = "persimmon-canary"
	rec.RecordCall(CallEvent{Tool: "import", Action: "memory", Command: "remember", Outcome: "error",
		ArgsRedacted: `{"action":"memory","args":{"command":"remember","name":"port","content":"` + canary + `","description":"` + canary + `"}}`,
		BodyRedacted: "invalid type"})
	// Arguments sent as a JSON string, and a body cut at the cap.
	rec.RecordCall(CallEvent{Tool: "import", Action: "memory", Command: "supersede", ArgsRedacted: `{"args":"{\"content\":\"` + canary + `\"}"}`})
	rec.RecordCall(CallEvent{Tool: "memory", Command: "remember", ArgsRedacted: `{"content":"` + canary})
	rec.RecordCall(CallEvent{Tool: "query", Action: "memory", Command: "agent_recall", ArgsRedacted: `{"query":"plain"}`})
	if err := rec.Close(); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(ledgerRaw(t, path), []byte(canary)) {
		t.Error("the ledger stores the text of a memory write")
	}
	calls, err := reopenRO(t, st).Calls(ctx, CallFilter{})
	if err != nil || len(calls) != 4 {
		t.Fatalf("calls = %d, %v", len(calls), err)
	}
	var all string
	for _, c := range calls {
		all += c.ArgsRedacted + "\n"
	}
	for _, kept := range []string{`"name":"port"`, `{"query":"plain"}`} {
		if !strings.Contains(all, kept) {
			t.Errorf("stored args lost %s: %s", kept, all)
		}
	}
}
