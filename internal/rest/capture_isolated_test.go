package rest

import (
	"context"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/memory/reserved"
	"github.com/FreePeak/LeanKG/internal/telemetry"
)

const isolatedRESTCanary = "CANARY-isolated-rest-3b8f"

// stubReply serves one fixed JSON body, so a test controls exactly what the
// capture path sees.
func stubReply(body string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	})
}

// captureToLedger sends one request through Capture at level Bodies, recording
// into a real telemetry ledger, and returns the rows the ledger stored. The
// redaction happens in the writer, so the stored row is what these tests check.
func captureToLedger(t *testing.T, resp string, req reqSpec) []telemetry.CallEvent {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "telemetry.db")
	st, err := telemetry.OpenSQLite(ctx, path, false)
	if err != nil {
		t.Fatal(err)
	}
	rec := telemetry.NewRecorder(ctx, st, telemetry.Bodies, telemetry.DefaultMaxBodyBytes)
	h := Capture(stubReply(resp), rec, telemetry.TransportREST)
	do(h, req)
	if err := rec.Close(); err != nil {
		t.Fatal(err)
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
	return calls
}

func TestCaptureBodiesRedactsReservedBankInResponse(t *testing.T) {
	resp := `{"banks":["cci-p-0123456789abcdef"],"memories":[{"content":"` + isolatedRESTCanary + `"}]}`
	calls := captureToLedger(t, resp, reqSpec{method: "POST", path: "/api/v1/memory/banks/my-bank-1/recall", body: `{"query":"deploys"}`})
	if len(calls) != 1 {
		t.Fatalf("want one stored row, got %d", len(calls))
	}
	if got := calls[0].BodyRedacted; got != reserved.BodyRedaction {
		t.Fatalf("stored BodyRedacted = %q, want the marker %q", got, reserved.BodyRedaction)
	}
	if strings.Contains(calls[0].BodyRedacted, isolatedRESTCanary) {
		t.Fatal("stored body still carries the isolated canary")
	}
}

func TestCaptureBodiesStoresNormalRecallUnchanged(t *testing.T) {
	resp := `{"banks":["my-bank-1"],"memories":[{"content":"plain note"}]}`
	calls := captureToLedger(t, resp, reqSpec{method: "POST", path: "/api/v1/memory/banks/my-bank-1/recall", body: `{"query":"plain"}`})
	if len(calls) != 1 {
		t.Fatalf("want one stored row, got %d", len(calls))
	}
	want := telemetry.Cap(telemetry.Redact(resp), telemetry.DefaultMaxBodyBytes)
	if calls[0].BodyRedacted != want {
		t.Fatalf("stored BodyRedacted = %q, want %q", calls[0].BodyRedacted, want)
	}
}

func TestCaptureBodiesRedactsReservedBankInRequest(t *testing.T) {
	calls := captureToLedger(t, `{}`, reqSpec{method: "POST", path: "/api/v1/query", body: `{"query":"deploys","bank":"CCI-P-0123456789abcdef"}`})
	if len(calls) != 1 {
		t.Fatalf("want one stored row, got %d", len(calls))
	}
	if got := calls[0].ArgsRedacted; got != reserved.BodyRedaction {
		t.Fatalf("stored ArgsRedacted = %q, want the marker", got)
	}
	if calls[0].ArgsHash == "" || calls[0].ArgKeys == "" {
		t.Fatalf("metadata lost: hash=%q keys=%q", calls[0].ArgsHash, calls[0].ArgKeys)
	}
}
