package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/auth"
	"github.com/FreePeak/LeanKG/internal/portfolioreg"
	"github.com/FreePeak/LeanKG/internal/store"
)

// hubStore is an empty SQLite store with no token source in the environment.
func hubStore(t *testing.T) store.Backend {
	t.Helper()
	for _, k := range []string{"LEANKG_TOKEN_ADMIN", "LEANKG_TOKEN_CONTRIBUTOR", "LEANKG_TOKEN_VIEWER"} {
		t.Setenv(k, "")
	}
	t.Setenv("LEANKG_HOME", t.TempDir())
	st, err := store.OpenBackend(context.Background(), store.OpenOptions{ProjectDir: t.TempDir(), Engine: store.EngineSQLite, Mode: store.RW})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	return st
}

func hubMint(t *testing.T, st auth.Store, req auth.MintRequest) string {
	t.Helper()
	secret, _, err := auth.Mint(context.Background(), st, req)
	if err != nil {
		t.Fatal(err)
	}
	return secret
}

// The project registry claims a directory for whatever org the body names, so
// an admin token limited to one org or project may not use it.
func TestProjectRegistryNeedsAServerAdmin(t *testing.T) {
	st := hubStore(t)
	root := restRoot(st, true, projectAdminRoute(st, nil, portfolioreg.Options{Engine: store.EngineSQLite}), http.NotFoundHandler(), http.NotFoundHandler())
	for name, req := range map[string]auth.MintRequest{
		"org-scoped":     {Name: "o", Role: "admin", OrgID: "org-a"},
		"project-scoped": {Name: "p", Role: "admin", Scopes: []string{"project:alpha"}},
	} {
		r := httptest.NewRequest(http.MethodPost, "/api/v1/projects", strings.NewReader(`{"dir":"x","org_id":"org-b"}`))
		r.Header.Set("Authorization", "Bearer "+hubMint(t, st, req))
		rec := httptest.NewRecorder()
		root.ServeHTTP(rec, r)
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s admin registry call = %d %s; want 403", name, rec.Code, rec.Body)
		}
	}
}
