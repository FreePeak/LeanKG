package httpx

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const allowedOrigin = "https://app.example.com"

func corsRequest(h http.Handler, method, origin string, extra map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "/api/index/status", nil)
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	for k, v := range extra {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestCORSPreflightAllowedOriginSkipsNext(t *testing.T) {
	called := false
	h := CORS([]string{allowedOrigin}, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called = true }))

	rec := corsRequest(h, http.MethodOptions, allowedOrigin, map[string]string{"Access-Control-Request-Method": "GET"})

	if called {
		t.Fatal("next ran for a preflight; the auth gate behind it must not see it")
	}
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", rec.Code)
	}
	want := map[string]string{
		"Access-Control-Allow-Origin":  allowedOrigin,
		"Access-Control-Allow-Methods": "GET, POST",
		"Access-Control-Allow-Headers": "Authorization, Content-Type, X-CSRF-Token",
		"Access-Control-Max-Age":       "600",
		"Vary":                         "Origin",
	}
	for k, v := range want {
		if got := rec.Header().Get(k); got != v {
			t.Errorf("%s = %q, want %q", k, got, v)
		}
	}
}

func TestCORSDisallowedOriginGetsNoCORSHeaders(t *testing.T) {
	called := false
	h := CORS([]string{allowedOrigin}, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		called = true
		w.WriteHeader(http.StatusTeapot)
	}))

	for _, origin := range []string{"https://evil.example.com", "http://app.example.com", "https://app.example.com:8443", "null"} {
		called = false
		rec := corsRequest(h, http.MethodGet, origin, nil)
		if !called || rec.Code != http.StatusTeapot {
			t.Errorf("origin %q: called = %v, status = %d; a plain request must pass through", origin, called, rec.Code)
		}
		for k := range rec.Header() {
			if strings.HasPrefix(k, "Access-Control-") {
				t.Errorf("origin %q: got %s, want no CORS headers", origin, k)
			}
		}
	}

	called = false
	rec := corsRequest(h, http.MethodOptions, "https://evil.example.com", map[string]string{"Access-Control-Request-Method": "GET"})
	if !called || rec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Errorf("disallowed preflight: called = %v, ACAO = %q; want passthrough without ACAO", called, rec.Header().Get("Access-Control-Allow-Origin"))
	}
}

func TestCORSSimpleRequestFromAllowedOriginPassesThrough(t *testing.T) {
	h := CORS([]string{allowedOrigin}, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))

	rec := corsRequest(h, http.MethodGet, allowedOrigin, nil)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401 from next", rec.Code)
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != allowedOrigin {
		t.Errorf("ACAO = %q, want %q", got, allowedOrigin)
	}
	if got := rec.Header().Get("Vary"); got != "Origin" {
		t.Errorf("Vary = %q, want Origin", got)
	}
}

func TestCORSNeverSendsCredentialsOrWildcard(t *testing.T) {
	h := CORS([]string{allowedOrigin}, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	for _, rec := range []*httptest.ResponseRecorder{
		corsRequest(h, http.MethodGet, allowedOrigin, nil),
		corsRequest(h, http.MethodOptions, allowedOrigin, map[string]string{"Access-Control-Request-Method": "POST"}),
	} {
		if _, ok := rec.Header()["Access-Control-Allow-Credentials"]; ok {
			t.Error("Access-Control-Allow-Credentials must never be sent")
		}
		if rec.Header().Get("Access-Control-Allow-Origin") == "*" {
			t.Error("Access-Control-Allow-Origin must never be *")
		}
	}
}

func TestCORSEmptyAllowlistIsNoOp(t *testing.T) {
	var next http.Handler = http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})
	h := CORS(nil, next)
	rec := corsRequest(h, http.MethodOptions, allowedOrigin, map[string]string{"Access-Control-Request-Method": "GET"})
	if rec.Header().Get("Access-Control-Allow-Origin") != "" || rec.Header().Get("Vary") != "" {
		t.Errorf("empty allowlist added headers: %v", rec.Header())
	}
}

func TestParseOrigins(t *testing.T) {
	got, err := ParseOrigins(" https://app.example.com , http://localhost:5173,,")
	if err != nil {
		t.Fatalf("valid list: %v", err)
	}
	if len(got) != 2 || got[0] != "https://app.example.com" || got[1] != "http://localhost:5173" {
		t.Errorf("got %q, want the two origins with empty entries skipped", got)
	}
	if got, err := ParseOrigins(""); err != nil || len(got) != 0 {
		t.Errorf("empty value: got %q, %v; want no origins and no error", got, err)
	}
	for _, bad := range []string{
		"*",
		"https://*.example.com",
		"https://app.example.com/",
		"https://app.example.com/path",
		"https://app.example.com?x=1",
		"https://app.example.com#f",
		"app.example.com",
		"//app.example.com",
		"ftp://app.example.com",
		"https://",
		"https://user@app.example.com",
		"https://app.example.com,*",
	} {
		if got, err := ParseOrigins(bad); err == nil {
			t.Errorf("ParseOrigins(%q) = %q, want an error", bad, got)
		}
	}
}
