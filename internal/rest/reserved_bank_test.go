package rest

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/memory"
)

const (
	reservedBankStem   = "cci-p-0123456789abcdef"
	reservedBankCanary = "CANARY-reserved-bank-7f3a"
)

// reservedBankNames are the raw spellings of the reserved bank a client can
// send. Every one must be refused.
var reservedBankNames = []string{
	reservedBankStem,
	strings.ToUpper(reservedBankStem),
	"Cci-P-0123456789abcdef",
	"%63ci-p-0123456789abcdef",
	"%63%43%49-p-0123456789abcdef",
}

// bankRouteFamilies lists every route under a bank segment ({bank} is %s).
// Each family is tried with GET, PUT, POST and DELETE.
var bankRouteFamilies = []string{
	"/v1/default/banks/%s",
	"/v1/default/banks/%s/memories",
	"/v1/default/banks/%s/memories/recall",
	"/v1/default/banks/%s/reflect",
	"/v1/default/banks/%s/stats",
	"/v1/default/banks/%s/documents/doc1",
	"/v1/default/banks/%s/memories/mem1",
	"/api/v1/memory/banks/%s/memories",
	"/api/v1/memory/banks/%s/recall",
	"/api/v1/memory/banks/%s/inject",
}

var bankMethods = []string{http.MethodGet, http.MethodPut, http.MethodPost, http.MethodDelete}

// seedReservedBank writes a canary bank file under the reserved name and
// returns its path.
func seedReservedBank(t *testing.T, mem *memory.Memory) string {
	t.Helper()
	dir := filepath.Join(mem.Root(), "banks")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, reservedBankStem+".jsonl")
	if err := os.WriteFile(path, []byte(`{"id":"canary","content":"`+reservedBankCanary+`"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func serveBankRequest(h http.Handler, method, path string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(`{"query":"x","entries":[{"content":"x"}]}`))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// TestReservedBankRefusedByRawName proves that no route, method or spelling
// of the reserved bank name reaches a handler, and that the bank file is
// neither read back, changed, nor joined by a new file.
func TestReservedBankRefusedByRawName(t *testing.T) {
	e, mem := newEngine(t)
	h := gatedHandler(e, mem, WithHindsightCompat())
	bankFile := seedReservedBank(t, mem)
	want, err := os.ReadFile(bankFile)
	if err != nil {
		t.Fatal(err)
	}
	bankDir := filepath.Dir(bankFile)

	for _, name := range reservedBankNames {
		for _, family := range bankRouteFamilies {
			for _, method := range bankMethods {
				path := fmt.Sprintf(family, name)
				rec := serveBankRequest(h, method, path)
				if rec.Code != http.StatusForbidden {
					t.Errorf("%s %s: status %d, want 403", method, path, rec.Code)
				}
				body := strings.ToLower(rec.Body.String())
				if strings.Contains(body, "cci") || strings.Contains(body, "canary") {
					t.Errorf("%s %s: body echoes the reserved bank: %s", method, path, rec.Body.String())
				}
				got, err := os.ReadFile(bankFile)
				if err != nil || !bytes.Equal(got, want) {
					t.Errorf("%s %s: reserved bank file changed (err %v)", method, path, err)
				}
				entries, err := os.ReadDir(bankDir)
				if err != nil || len(entries) != 1 {
					t.Errorf("%s %s: bank dir has %d entries after request (err %v), want 1", method, path, len(entries), err)
				}
			}
		}
	}
}

// TestOrdinaryBanksNotRefused checks that banks outside the reserved prefix,
// including ones that only look similar, are not caught by the guard.
func TestOrdinaryBanksNotRefused(t *testing.T) {
	e, mem := newEngine(t)
	h := gatedHandler(e, mem, WithHindsightCompat())
	for _, name := range []string{"cc-global", "ccarchive", "myproject-1a2b3c4d"} {
		for _, family := range bankRouteFamilies {
			for _, method := range bankMethods {
				path := fmt.Sprintf(family, name)
				if rec := serveBankRequest(h, method, path); rec.Code == http.StatusForbidden {
					t.Errorf("%s %s: status 403, want the route's own answer", method, path)
				}
			}
		}
	}
}

// bodyReservedBankNames are the reserved bank spellings a JSON string value can
// carry. They are raw JSON text, so the escapes are real JSON escapes.
var bodyReservedBankNames = []string{
	reservedBankStem,
	strings.ToUpper(reservedBankStem),
	"Cci-P-0123456789abcdef",
	`cci-p-0123456789abcdef`,
	`CCI-p-0123456789abcdef`,
}

// bankBodyRoutes are the requests that take a bank name in a JSON body. key is
// the field name (Go's decoder matches it case-insensitively), bank the JSON
// string content.
var bankBodyRoutes = []struct {
	path string
	body func(key, bank string) string
}{
	{"/api/v1/memory/session/retain", func(key, bank string) string {
		return fmt.Sprintf(`{"session_id":"s1","turns":["x"],"scope":"global","%s":"%s"}`, key, bank)
	}},
	{"/api/v1/memory/session/recall", func(key, bank string) string {
		return fmt.Sprintf(`{"query":"x","limit":5,"scope":"global","%s":"%s"}`, key, bank)
	}},
}

// assertRefusedUntouched checks a refused request: 403, no echo of the reserved
// name or canary, the reserved bank file byte-identical, and no new file.
func assertRefusedUntouched(t *testing.T, label string, rec *httptest.ResponseRecorder, bankFile string, want []byte) {
	t.Helper()
	if rec.Code != http.StatusForbidden {
		t.Errorf("%s: status %d, want 403", label, rec.Code)
	}
	body := strings.ToLower(rec.Body.String())
	if strings.Contains(body, "cci") || strings.Contains(body, "canary") {
		t.Errorf("%s: body echoes the reserved bank: %s", label, rec.Body.String())
	}
	got, err := os.ReadFile(bankFile)
	if err != nil || !bytes.Equal(got, want) {
		t.Errorf("%s: reserved bank file changed (err %v)", label, err)
	}
	entries, err := os.ReadDir(filepath.Dir(bankFile))
	if err != nil || len(entries) != 1 {
		t.Errorf("%s: bank dir has %d entries after request (err %v), want 1", label, len(entries), err)
	}
}

// TestReservedBankRefusedInBody proves that a reserved bank named in a JSON
// body of the session routes gets the same 403 as one named in the path.
func TestReservedBankRefusedInBody(t *testing.T) {
	e, mem := newEngine(t)
	h := gatedHandler(e, mem, WithHindsightCompat())
	bankFile := seedReservedBank(t, mem)
	want, err := os.ReadFile(bankFile)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range bodyReservedBankNames {
		for _, key := range []string{"bank", "BANK"} {
			for _, route := range bankBodyRoutes {
				body := route.body(key, name)
				rec := serveJSONRequest(h, route.path, body)
				assertRefusedUntouched(t, route.path+" "+body, rec, bankFile, want)
			}
		}
	}
}

// TestReservedBankNamedInQueryIsNotRead pins that the query string cannot
// address a bank: the bank-less inject route ignores ?bank= and must leave the
// reserved file alone and not echo the name.
func TestReservedBankNamedInQueryIsNotRead(t *testing.T) {
	e, mem := newEngine(t)
	h := gatedHandler(e, mem, WithHindsightCompat())
	bankFile := seedReservedBank(t, mem)
	want, err := os.ReadFile(bankFile)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range reservedBankNames {
		rec := serveBankRequest(h, http.MethodGet, "/api/v1/memory/inject?scope=global&bank="+name)
		if strings.Contains(rec.Body.String(), reservedBankCanary) || strings.Contains(strings.ToLower(rec.Body.String()), "cci-") {
			t.Errorf("query bank %q: body leaks the reserved bank: %s", name, rec.Body.String())
		}
		got, err := os.ReadFile(bankFile)
		if err != nil || !bytes.Equal(got, want) {
			t.Errorf("query bank %q: reserved bank file changed (err %v)", name, err)
		}
	}
}

// TestOrdinaryBanksNotRefusedInBody checks that the body guard leaves ordinary
// banks alone: the session routes answer their own status, not 403.
func TestOrdinaryBanksNotRefusedInBody(t *testing.T) {
	e, mem := newEngine(t)
	h := gatedHandler(e, mem, WithHindsightCompat())
	for _, name := range []string{"cc-global", "ccarchive"} {
		for _, key := range []string{"bank", "BANK"} {
			for _, route := range bankBodyRoutes {
				body := route.body(key, name)
				if rec := serveJSONRequest(h, route.path, body); rec.Code == http.StatusForbidden {
					t.Errorf("%s %s: status 403, want the route's own answer", route.path, body)
				}
			}
		}
	}
}

func serveJSONRequest(h http.Handler, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}
