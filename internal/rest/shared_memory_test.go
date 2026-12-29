package rest_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/auth"
	"github.com/FreePeak/LeanKG/internal/core"
	"github.com/FreePeak/LeanKG/internal/memory"
	"github.com/FreePeak/LeanKG/internal/rest"
	"github.com/FreePeak/LeanKG/internal/store"
)

// Under --memory-global one tree holds every project's banks, so a caller
// limited to some projects reaches only the bank of the project it is served.
func TestSharedMemoryBanksNeedTheServedProject(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	ctx := context.Background()
	dir := t.TempDir()
	st, err := store.OpenBackend(ctx, store.OpenOptions{DBPath: dir + "/.leankg/leankg.db", Mode: store.RW})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	mem, err := memory.Open(ctx, dir, true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { mem.Close() })
	if err := mem.RetainRaw(ctx, "otherrepo-bank", []memory.Entry{{Content: "private zebra"}}); err != nil {
		t.Fatal(err)
	}
	eng := core.New(st, core.Options{Memory: mem, ProjectDir: dir})
	h := rest.Handler(eng, mem, rest.WithHindsightCompat())
	limited := auth.AuthContext{Via: auth.ViaAnonymous, Role: auth.Admin}
	do := func(ac *auth.AuthContext, method, url, body string) (int, string) {
		r := httptest.NewRequest(method, url, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		c := auth.WithRole(r.Context(), auth.Admin)
		if ac != nil {
			c = auth.WithAuth(c, *ac)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r.WithContext(c))
		return w.Code, w.Body.String()
	}
	own := memory.BankName(dir)
	for _, c := range [][3]string{
		{"POST", "/api/v1/memory/banks/otherrepo-bank/recall", `{"query":"zebra"}`},
		{"POST", "/api/v1/memory/banks/otherrepo-bank/memories", `{"entries":[{"content":"planted"}]}`},
		{"GET", "/api/v1/memory/banks/otherrepo-bank/inject", ""},
		{"GET", "/v1/default/banks/otherrepo-bank/memories", ""},
		{"GET", "/api/v1/memory/inject?scope=global", ""},
		{"POST", "/api/v1/memory/session/recall", `{"query":"zebra","bank":"otherrepo-bank"}`},
		{"POST", "/api/v1/memory/session/retain", `{"session_id":"s","bank":"otherrepo-bank","turns":["planted"],"retained_through_user_turn":1}`},
		{"POST", "/api/v1/query", `{"action":"memory","args":{"command":"snapshot"}}`},
		{"POST", "/api/v1/query", `{"action":"memory","query":"zebra","args":{"command":"search"}}`},
		{"POST", "/api/v1/query", `{"action":"memory","args":{"command":"session_recall","bank":"otherrepo-bank"}}`},
		{"POST", "/api/v1/import", `{"action":"memory","command":"add","args":{"file":"MEMORY.md","text":"planted"}}`},
		{"POST", "/api/v1/import", `{"action":"memory","command":"create","args":{"path":"topics/x.md","content":"planted"}}`},
		{"POST", "/api/v1/import", `{"action":"memory","command":"session_retain","args":{"session_id":"s","bank":"otherrepo-bank","turns":["planted"],"retained_through_user_turn":1}}`},
		{"POST", "/api/v1/import", `{"action":"memory","command":"delete_document","args":{"bank":"otherrepo-bank","document_id":"d"}}`},
	} {
		if code, body := do(&limited, c[0], c[1], c[2]); code != http.StatusForbidden || strings.Contains(body, "private zebra") {
			t.Errorf("limited %s %s %s: %d %s, want 403", c[0], c[1], c[2], code, body)
		}
	}
	for _, c := range [][3]string{
		{"POST", "/api/v1/memory/banks/" + own + "/memories", `{"entries":[{"content":"mine zebra"}]}`},
		{"POST", "/api/v1/memory/banks/" + own + "/recall", `{"query":"zebra"}`},
		{"POST", "/api/v1/query", `{"action":"memory","args":{"command":"session_recall"}}`},
	} {
		if code, body := do(&limited, c[0], c[1], c[2]); code != http.StatusOK {
			t.Errorf("limited, own bank %s %s: %d %s", c[0], c[1], code, body)
		}
	}
	if code, body := do(nil, "POST", "/api/v1/memory/banks/otherrepo-bank/recall", `{"query":"zebra"}`); code != http.StatusOK || !strings.Contains(body, "private zebra") {
		t.Fatalf("an unlimited caller keeps every bank: %d %s", code, body)
	}
}
