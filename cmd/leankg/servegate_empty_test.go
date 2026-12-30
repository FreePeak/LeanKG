package main

import (
	"bytes"
	"context"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/auth"
	"github.com/FreePeak/LeanKG/internal/leankghome"
	"github.com/FreePeak/LeanKG/internal/store"
)

// A serve started beside the first index finds a store without tables: the gate
// is off without a warning, and a token made later closes it.
func TestServeOverAStoreWithoutTablesReadsTheGateAgain(t *testing.T) {
	isolateIndex(t)
	ctx := context.Background()
	dir := t.TempDir()
	if err := leankghome.PrepareDatabase(store.SQLitePath(dir)); err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	if serveGateOn(ctx, dir, store.EngineSQLite, "") {
		t.Error("a store without tables turned the gate on")
	}
	if strings.Contains(logs.String(), "gate state unknown") {
		t.Errorf("a normal start warns: %s", logs.String())
	}
	st, err := openStore(ctx, dir, "", store.RW)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	// A listener beyond loopback, over the handle serve keeps.
	h := uiOpenGate(st, "0.0.0.0:8081", "the file reader", http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	answer := func() int {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/file", nil))
		return w.Code
	}
	// Unknown (no tables yet) and off (no token) both refuse it.
	for _, state := range []string{"unknown", "off"} {
		if got := answer(); got != http.StatusForbidden {
			t.Errorf("gate %s, beyond loopback: %d", state, got)
		}
		if err := st.Migrate(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := auth.Mint(ctx, st, auth.MintRequest{Name: "t", Role: "viewer"}); err != nil {
		t.Fatal(err)
	}
	if got := answer(); got != http.StatusOK {
		t.Errorf("after a token was made: %d", got)
	}
}
