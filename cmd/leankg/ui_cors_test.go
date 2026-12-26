package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

const uiCORSOrigin = "https://app.example.com"

// TestUIListenerCORSOutermostWithGateOn pins the wrapper order on the --ui
// listener: with the bearer gate on, a preflight is answered without a token
// (a browser never attaches one to it) and the gate's own 401 still carries
// the allowed origin, so the page can read it.
func TestUIListenerCORSOutermostWithGateOn(t *testing.T) {
	r := newGrantRig(t)
	dash := dashboardHandler(r.st, "127.0.0.1:8081", r.router, engineOver(t, r.gamma), nil, []string{uiCORSOrigin})
	r.mint("viewer") // a live token turns the gate on

	pre := httptest.NewRequest(http.MethodOptions, "/api/index/status", nil)
	pre.Header.Set("Origin", uiCORSOrigin)
	pre.Header.Set("Access-Control-Request-Method", "GET")
	pre.Header.Set("Access-Control-Request-Headers", "authorization")
	rec := httptest.NewRecorder()
	dash.ServeHTTP(rec, pre)
	if rec.Code != http.StatusNoContent || rec.Header().Get("Access-Control-Allow-Origin") != uiCORSOrigin {
		t.Fatalf("preflight without token = %d ACAO %q, want 204 with %q", rec.Code, rec.Header().Get("Access-Control-Allow-Origin"), uiCORSOrigin)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/index/status", nil)
	req.Header.Set("Origin", uiCORSOrigin)
	rec = httptest.NewRecorder()
	dash.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized || rec.Header().Get("Access-Control-Allow-Origin") != uiCORSOrigin {
		t.Fatalf("GET without token = %d ACAO %q, want 401 carrying %q", rec.Code, rec.Header().Get("Access-Control-Allow-Origin"), uiCORSOrigin)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/index/status", nil)
	req.Header.Set("Origin", "https://evil.example.com")
	rec = httptest.NewRecorder()
	dash.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized || rec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("other origin = %d ACAO %q, want 401 without ACAO", rec.Code, rec.Header().Get("Access-Control-Allow-Origin"))
	}
}
