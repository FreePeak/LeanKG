package main

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/auth"
	"github.com/FreePeak/LeanKG/internal/dashboard"
	"github.com/FreePeak/LeanKG/internal/httpx"
)

// TestUsageRoutesNeedServerAdmin pins who reads usage data (prompts and code)
// on the one dashboard listener.
func TestUsageRoutesNeedServerAdmin(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("LEANKG_HOME", t.TempDir())
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	r := newGrantRig(t)
	usage, err := newUsageServer(r.router, dashboard.Options{UserHome: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	const overview, caps = "/api/dashboard/v1/overview", "/api/dashboard/v1/capabilities"
	on := func(addr string) http.Handler {
		return dashboardHandler(r.st, addr, r.router, engineOver(t, r.gamma), nil, usage)
	}
	h := on("127.0.0.1:8081")
	if code, body := get(t, h, "", caps); code != http.StatusOK || !strings.Contains(body, `"code":true`) {
		t.Fatalf("open loopback: %d %s", code, body)
	}
	if code, _ := get(t, on("0.0.0.0:8081"), "", overview); code != http.StatusForbidden {
		t.Errorf("open server beyond loopback = %d, want 403", code)
	}

	guarded := httpx.BrowserGuard(openGate(r.st), "", h)
	browser := func(method, host string, hdr map[string]string) int {
		req := httptest.NewRequest(method, "http://"+host+"/api/dashboard/v1/consent", strings.NewReader(`{"capture":"off"}`))
		req = req.WithContext(context.WithValue(req.Context(), http.LocalAddrContextKey, &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 8081}))
		for k, v := range hdr {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		guarded.ServeHTTP(rec, req)
		return rec.Code
	}
	if code := browser(http.MethodGet, "evil.example", nil); code != http.StatusForbidden {
		t.Errorf("foreign Host = %d, want 403", code)
	}
	if code := browser(http.MethodPost, "127.0.0.1:8081", map[string]string{"Origin": "https://evil.example", "Sec-Fetch-Site": "cross-site", "Content-Type": "application/json"}); code != http.StatusForbidden {
		t.Errorf("cross-site write = %d, want 403", code)
	}

	admin := r.mint("admin") // a live token turns the gate on
	org, _, err := auth.Mint(context.Background(), r.st, auth.MintRequest{Role: "admin", OrgID: "org-synthetic"})
	if err != nil {
		t.Fatal(err)
	}
	for who, c := range map[string]struct {
		token string
		want  int
	}{
		"nobody": {"", 401}, "viewer": {r.mint("viewer"), 403}, "contributor": {r.mint("contributor"), 403},
		"project-scoped admin": {r.mint("admin", "project:gamma"), 403}, "org-scoped admin": {org, 403}, "server admin": {admin, 200},
	} {
		if code, body := get(t, h, c.token, overview); code != c.want {
			t.Errorf("%s: %d, want %d; %s", who, code, c.want, body)
		}
	}
}
