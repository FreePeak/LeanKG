package main

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/auth"
	"github.com/FreePeak/LeanKG/internal/webhook"
)

// hubServe serves ep on a loopback port through the serve path and returns its
// address.
func hubServe(t *testing.T, ep endpoint) string {
	t.Helper()
	ep.addr = "127.0.0.1:0"
	ls, err := bindAll(ep)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- runServers(ctx, ls...) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("serve: %v", err)
		}
	})
	return ls[0].ln.Addr().String()
}

// An open server on loopback must not be drivable by a web page in the user's
// browser, while the CLI, curl and agents keep working.
func TestServeRefusesWebPagesOnAnOpenServer(t *testing.T) {
	st := hubStore(t)
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	addr := hubServe(t, endpoint{h: ok, open: openGate(st)})
	call := func(method, path, host string, headers ...string) int {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), method, "http://"+addr+path, strings.NewReader(`{"role":"admin"}`))
		if err != nil {
			t.Fatal(err)
		}
		if host != "" {
			req.Host = host
		}
		for i := 0; i+1 < len(headers); i += 2 {
			req.Header.Set(headers[i], headers[i+1])
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		return res.StatusCode
	}
	const token = "/api/v1/auth/token"
	for name, c := range map[string]struct {
		method, path, host string
		headers            []string
		want               int
	}{
		"foreign Host (DNS rebinding)": {"POST", token, "attacker.example", []string{"Content-Type", "text/plain"}, 403},
		"foreign Host on a read":       {"GET", "/api/v1/status", "attacker.example:9700", nil, 403},
		"cross-site Origin":            {"POST", "/mcp", "", []string{"Origin", "http://attacker.example", "Content-Type", "application/json"}, 403},
		"cross-site fetch metadata":    {"POST", token, "", []string{"Sec-Fetch-Site", "cross-site", "Content-Type", "application/json"}, 403},
		"browser text/plain body":      {"POST", token, "", []string{"Sec-Fetch-Site", "same-origin", "Content-Type", "text/plain"}, 415},
		"same-origin browser JSON":     {"POST", token, "", []string{"Sec-Fetch-Site", "same-origin", "Content-Type", "application/json; charset=utf-8"}, 200},
		"same-origin ConnectRPC":       {"POST", "/x.v1.S/M", "", []string{"Origin", "http://" + addr, "Content-Type", "application/grpc-web+proto"}, 200},
		"curl -d, no Origin":           {"POST", token, "", []string{"Content-Type", "application/x-www-form-urlencoded"}, 200},
		"localhost name":               {"POST", token, "localhost:9700", nil, 200},
		// The webhook proves itself with its secret, and a git host may send a form.
		"webhook through a tunnel": {"POST", webhook.Path, "hooks.example", []string{"Content-Type", "application/x-www-form-urlencoded"}, 200},
	} {
		if got := call(c.method, c.path, c.host, c.headers...); got != c.want {
			t.Errorf("%s: %d; want %d", name, got, c.want)
		}
	}
	// With the gate on, a token is the credential and a proxy's Host is fine.
	hubMint(t, st, auth.MintRequest{Name: "gate", Role: "viewer"})
	if got := call("POST", token, "hub.example"); got != 200 {
		t.Errorf("gated server behind a proxy = %d; want 200", got)
	}
}
