package main

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/FreePeak/LeanKG/internal/auth"
	"github.com/FreePeak/LeanKG/internal/store"
	"github.com/FreePeak/LeanKG/internal/telemetry"
)

// TestParseDashboardFlagsDecidesTheModeFromTheParsedValues: the mode is
// decided by what the ONE flag set parsed, not by a scan of argv.
func TestParseDashboardFlagsDecidesTheModeFromTheParsedValues(t *testing.T) {
	cases := map[string]dashboardMode{
		"":                                dashboardModeWeb,
		"--project /tmp/x":                dashboardModeWeb,
		"--addr 127.0.0.1:9701 --no-open": dashboardModeWeb,
		"--format json":                   dashboardModeTables,
		"--format=text":                   dashboardModeTables,
		"-format text":                    dashboardModeTables,
		"--since 7d --format json":        dashboardModeTables,
		"--addr 127.0.0.1:9701 --no-open --format text": dashboardModeTables,
	}
	for in, want := range cases {
		var args []string
		if in != "" {
			args = strings.Fields(in)
		}
		if got := mustParseDashboardFlags(t, args).mode; got != want {
			t.Errorf("parseDashboardFlags(%q).mode = %v, want %v", in, got, want)
		}
	}
}

// TestBareDashboardTakesTheWebPath: a bare `leankg dashboard` starts the web
// dashboard (DS-20). The decision is asserted on the PARSED flags, never by
// running the verb: the web path binds a port, opens a browser and serves
// until a signal, so a bare run in a test would hang and leave a listener
// behind.
func TestBareDashboardTakesTheWebPath(t *testing.T) {
	f := mustParseDashboardFlags(t, nil)
	if f.mode != dashboardModeWeb {
		t.Errorf("bare `leankg dashboard` mode = %v, want the web mode", f.mode)
	}
	if f.addr != defaultDashboardAddr {
		t.Errorf("bare `leankg dashboard` addr = %q, want %q", f.addr, defaultDashboardAddr)
	}
}

// TestParseDashboardFlagsReadsTheWebFlagsTheTablesModeAlsoDeclares: the
// documented `leankg dashboard --addr 127.0.0.1:9701 --no-open --format text`
// must parse in ONE pass — the web flags and the table flags are one set.
func TestParseDashboardFlagsReadsTheWebFlagsTheTablesModeAlsoDeclares(t *testing.T) {
	f := mustParseDashboardFlags(t, []string{"--addr", "127.0.0.1:9701", "--no-open", "--format", "text"})
	if f.mode != dashboardModeTables {
		t.Errorf("mode = %v, want the tables mode", f.mode)
	}
	if f.addr != "127.0.0.1:9701" {
		t.Errorf("addr = %q, want 127.0.0.1:9701", f.addr)
	}
	if !f.noOpen {
		t.Error("--no-open must be read from the same flag set")
	}
	if f.format != "text" {
		t.Errorf("format = %q, want text", f.format)
	}
}

func TestRunDashboardWebRefusesNonLoopbackWithoutAllowRemote(t *testing.T) {
	t.Setenv("LEANKG_HOME", t.TempDir())
	err := runDashboardWeb(context.Background(), mustParseDashboardFlags(t, []string{"--addr", "0.0.0.0:0", "--no-open"}), io.Discard, nil)
	if err == nil || !strings.Contains(err.Error(), "allow-remote") {
		t.Fatalf("err = %v, want an allow-remote refusal", err)
	}
}

func TestRunDashboardWebRemoteNeedsToken(t *testing.T) {
	t.Setenv("LEANKG_HOME", t.TempDir())
	err := runDashboardWeb(context.Background(), mustParseDashboardFlags(t, []string{"--addr", "0.0.0.0:0", "--allow-remote", "--no-open"}), io.Discard, nil)
	if err == nil || !strings.Contains(err.Error(), "token") {
		t.Fatalf("err = %v, want a token refusal", err)
	}
}

func TestRunDashboardWebServesAndOpensStubbedBrowser(t *testing.T) {
	home := t.TempDir()
	t.Setenv("LEANKG_HOME", home)
	t.Setenv("HOME", home)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var opened string
	var status int
	opener := func(_ context.Context, url string) error {
		opened = url
		resp, err := http.Get(url + "api/dashboard/v1/overview")
		if err != nil {
			t.Errorf("GET overview: %v", err)
		} else {
			status = resp.StatusCode
			_ = resp.Body.Close()
		}
		cancel()
		return nil
	}
	var out strings.Builder
	err := runDashboardWeb(ctx, mustParseDashboardFlags(t, []string{"--addr", "127.0.0.1:0", "--since", "7d"}), &out, opener)
	if err != nil {
		t.Fatalf("runDashboardWeb: %v", err)
	}
	if !strings.HasPrefix(opened, "http://127.0.0.1:") {
		t.Errorf("opener got %q", opened)
	}
	if status != http.StatusOK {
		t.Errorf("overview status %d", status)
	}
	if _, err := os.Stat(telemetry.DBPath(home)); !os.IsNotExist(err) {
		t.Errorf("dashboard created the ledger (err=%v)", err)
	}
}

func TestRunDashboardWebNoOpenSkipsBrowser(t *testing.T) {
	t.Setenv("LEANKG_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		time.Sleep(300 * time.Millisecond)
		cancel()
	}()
	called := false
	opener := func(context.Context, string) error { called = true; return nil }
	if err := runDashboardWeb(ctx, mustParseDashboardFlags(t, []string{"--addr", "127.0.0.1:0", "--no-open"}), io.Discard, opener); err != nil {
		t.Fatalf("runDashboardWeb: %v", err)
	}
	if called {
		t.Errorf("--no-open still opened the browser")
	}
}

// Behind a proxy on the same host the request arrives on loopback under a
// public Host. A dashboard that asks every request for its token is gated, so
// the open-server Host rule does not apply to it; an open one keeps the rule.
func TestRunDashboardWebProxiedHost(t *testing.T) {
	for _, tc := range []struct {
		name   string
		args   []string
		bearer string
		want   int
	}{
		{"token, proxied host", []string{"--allow-remote", "--token", "t0k"}, "t0k", http.StatusOK},
		{"wrong token, proxied host", []string{"--allow-remote", "--token", "t0k"}, "nope", http.StatusUnauthorized},
		{"open, proxied host", nil, "", http.StatusForbidden},
		{"open, ignored token", []string{"--token", "t0k"}, "t0k", http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("LEANKG_HOME", t.TempDir())
			t.Setenv("HOME", t.TempDir())
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			status := 0
			opener := func(_ context.Context, url string) error {
				defer cancel()
				req, err := http.NewRequestWithContext(ctx, http.MethodGet, url+"api/dashboard/v1/overview", nil)
				if err != nil {
					return err
				}
				req.Host = "dash.example"
				req.Header.Set("Authorization", "Bearer "+tc.bearer)
				resp, err := http.DefaultClient.Do(req)
				if err != nil {
					t.Error(err)
					return nil
				}
				status = resp.StatusCode
				return resp.Body.Close()
			}
			args := append([]string{"--addr", "127.0.0.1:0"}, tc.args...)
			if err := runDashboardWeb(ctx, mustParseDashboardFlags(t, args), io.Discard, opener); err != nil {
				t.Fatal(err)
			}
			if status != tc.want {
				t.Errorf("status = %d, want %d", status, tc.want)
			}
		})
	}
}

// mustParseDashboardFlags parses args and fails the test on a parse error.
func mustParseDashboardFlags(t *testing.T, args []string) *dashboardFlags {
	t.Helper()
	f, err := parseDashboardFlags(args)
	if err != nil {
		t.Fatalf("parseDashboardFlags(%q): %v", args, err)
	}
	return f
}

// getRemote starts `leankg dashboard` with args and returns the status of each
// path for bearer.
func getRemote(t *testing.T, args []string, bearer string, paths ...string) []int {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var got []int
	opener := func(_ context.Context, url string) error {
		defer cancel()
		for _, p := range paths {
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, url+p, nil)
			if err != nil {
				return err
			}
			if bearer != "" {
				req.Header.Set("Authorization", "Bearer "+bearer)
			}
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				return err
			}
			got = append(got, resp.StatusCode)
			_ = resp.Body.Close()
		}
		return nil
	}
	args = append([]string{"--addr", "127.0.0.1:0"}, args...)
	if err := runDashboardWeb(ctx, mustParseDashboardFlags(t, args), io.Discard, opener); err != nil {
		t.Fatal(err)
	}
	return got
}

// accountProject is an indexed project in the per-project layout with accounts
// on, and a mint for its tokens.
func accountProject(t *testing.T) (string, func(role string, scopes ...string) string) {
	t.Helper()
	dir := t.TempDir()
	seedProjectDir(t, dir, "Sym")
	st, err := openFixtureStore(filepath.Join(dir, ".leankg", "leankg.db"), store.RW)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	mint := func(role string, scopes ...string) string {
		secret, _, err := auth.Mint(context.Background(), st, auth.MintRequest{Name: "t", Role: role, Scopes: scopes})
		if err != nil {
			t.Fatal(err)
		}
		return secret
	}
	return dir, mint
}

func accountEnv(t *testing.T) {
	t.Helper()
	t.Setenv("LEANKG_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	t.Setenv("LEANKG_STORE_LAYOUT", "project")
	for _, k := range []string{"LEANKG_TOKEN_ADMIN", "LEANKG_TOKEN_CONTRIBUTOR", "LEANKG_TOKEN_VIEWER", "LEANKG_DB_PATH", "LEANKG_DB_ENGINE"} {
		t.Setenv(k, "")
	}
}

// With --allow-remote and accounts on, one gate decides: a server admin token.
func TestRunDashboardWebRemoteWithAccounts(t *testing.T) {
	accountEnv(t)
	dir, mint := accountProject(t)
	admin, viewer, scoped := mint("admin"), mint("viewer"), mint("admin", "project:other")
	args := []string{"--project", dir, "--allow-remote", "--token", "static-t0k"}
	paths := []string{"api/dashboard/v1/overview", "api/search?q=Sym", ""}
	for who, c := range map[string]struct {
		bearer string
		want   []int
	}{
		"server admin": {admin, []int{200, 200, 200}},
		"viewer":       {viewer, []int{403, 403, 403}},
		"scoped admin": {scoped, []int{403, 403, 403}},
		"--token":      {"static-t0k", []int{401, 401, 401}},
		"nobody":       {"", []int{401, 401, 401}},
	} {
		if got := getRemote(t, args, c.bearer, paths...); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", who, got, c.want)
		}
	}
}
