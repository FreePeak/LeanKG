package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
)

// The dashboard's project switch makes the REST router's decision, so an
// org-scoped token learns nothing about a project outside its org. A switch is
// an answer to its caller only: the listener keeps serving what it served.
func TestDashboardSwitchKeepsTheOrgScope(t *testing.T) {
	f := newOrgFixture(t)
	dash := dashboardHandler(f.home, "127.0.0.1:8081", f.router, f.defaultEng, nil, nil)
	call := func(bearer, method, target, body string) (int, string) {
		req := httptest.NewRequest(method, target, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+bearer)
		rec := httptest.NewRecorder()
		dash.ServeHTTP(rec, req)
		out, _ := io.ReadAll(rec.Body)
		return rec.Code, string(out)
	}
	alpha, beta := url.QueryEscape(filepath.Base(f.alpha)), url.QueryEscape(filepath.Base(f.beta))
	switchTo := func(bearer, path string) (int, string) {
		return call(bearer, http.MethodPost, "/api/project/switch?project="+alpha, `{"path":"`+path+`"}`)
	}

	if code, body := switchTo(f.org1, realOrSelf(f.alpha)); code != http.StatusOK {
		t.Fatalf("own project = %d %s; want 200", code, body)
	}
	outside := realOrSelf(f.beta)
	for name, path := range map[string]string{
		"another org's project": outside,
		"a path inside it":      filepath.Join(outside, ".leankg"),
		"its bare name":         filepath.Base(outside),
		"the unclaimed default": realOrSelf(f.router.Default()),
		"a missing directory":   filepath.Join(t.TempDir(), "nope"),
		"an existing directory": t.TempDir(),
	} {
		if code, body := switchTo(f.org1, path); code != http.StatusForbidden || !strings.Contains(body, "LEANKG_ERROR_PERMISSION_DENIED") {
			t.Errorf("%s: switch = %d %s; want 403", name, code, body)
		}
	}
	// The data routes that name a project go through the same router.
	for _, target := range []string{"/api/search?q=BetaSym&project=" + beta, "/api/file?path=a.go&project=" + beta, "/api/search?q=DefaultSym"} {
		if code, body := call(f.org1, http.MethodGet, target, ""); code != http.StatusNotFound {
			t.Errorf("org token GET %s = %d %s; want 404", target, code, body)
		}
	}

	// An unscoped caller switches as before, and no one else is moved by it.
	code, body := call(f.legacy, http.MethodPost, "/api/project/switch", `{"path":"`+outside+`"}`)
	if code != http.StatusOK || !strings.Contains(body, `"select_with_project_param":true`) {
		t.Fatalf("unscoped switch = %d %s; want 200", code, body)
	}
	if code, body := call(f.legacy, http.MethodGet, "/api/search?q=DefaultSym", ""); code != http.StatusOK || !strings.Contains(body, "DefaultSym") {
		t.Fatalf("after a switch the listener serves %d %s; want the default project", code, body)
	}
}
