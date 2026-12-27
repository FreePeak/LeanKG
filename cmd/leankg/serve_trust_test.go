package main

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/FreePeak/LeanKG/internal/setupcfg"
)

// serveInProcess runs serve over REST on loopback for a fresh project until the
// test ends, and returns the project.
func serveInProcess(t *testing.T) string {
	t.Helper()
	for _, k := range []string{"HOME", "LEANKG_HOME", "CLAUDE_CONFIG_DIR"} {
		t.Setenv(k, t.TempDir())
	}
	for _, k := range []string{setupcfg.NoRepoExecEnv, setupcfg.ServeSetupEnv, "LEANKG_PROJECT_DIRS",
		"LEANKG_TOKEN_ADMIN", "LEANKG_TOKEN_VIEWER"} {
		t.Setenv(k, "")
	}
	dir, addr := t.TempDir(), "127.0.0.1:"+freePortStr(t)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- serve(ctx, []string{"--project", dir, "--rest", addr}) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("serve: %v", err)
		}
		if why := setupcfg.Distrust(dir); why != "" && setupcfg.RepoExecForbidden() == "" {
			t.Errorf("after serve returned: still distrusted: %s", why)
		}
	})
	client := &http.Client{Timeout: time.Second}
	deadline := time.After(30 * time.Second)
	for {
		if res, err := client.Get("http://" + addr + "/health"); err == nil {
			res.Body.Close()
			return dir
		}
		select {
		case err := <-done:
			t.Fatalf("serve returned early: %v", err)
		case <-deadline:
			t.Fatal("serve did not come up")
		case <-time.After(20 * time.Millisecond):
		}
	}
}

// A server others can reach takes no command and no link from the repository,
// also with one project and no webhook secret.
func TestServeGatedDistrustsRepositorySettings(t *testing.T) {
	for _, tc := range []struct {
		name, token, trust, secret string
		distrust                   bool
	}{
		{"open on loopback", "", "", "", false},
		{"env token", "c-tok", "", "", true},
		{"env token, operator trusts", "c-tok", "1", "", false},
		{"operator trust is ignored with a webhook secret", "c-tok", "1", "s3cret", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("LEANKG_TOKEN_CONTRIBUTOR", tc.token)
			t.Setenv("LEANKG_TRUST_REPO", tc.trust)
			t.Setenv(setupcfg.WebhookSecretEnv, tc.secret)
			dir := serveInProcess(t)
			if got := setupcfg.Distrust(dir); (got != "") != tc.distrust {
				t.Errorf("Distrust = %q, want distrusted=%v", got, tc.distrust)
			}
		})
	}
}

func TestServeGateTurningOnDistrustsRepositorySettings(t *testing.T) {
	t.Setenv("LEANKG_TOKEN_CONTRIBUTOR", "")
	t.Setenv("LEANKG_TRUST_REPO", "")
	t.Setenv(setupcfg.WebhookSecretEnv, "")
	dir := serveInProcess(t)
	if why := setupcfg.Distrust(dir); why != "" {
		t.Fatalf("open server: %s", why)
	}
	if _, stderr, code := runCLI(t, "auth", "token", "create", "--project", dir, "--name", "ci", "--role", "viewer"); code != 0 {
		t.Fatalf("token create: %d %s", code, stderr)
	}
	if why := setupcfg.Distrust(dir); why == "" {
		t.Error("a token was created while serving: repository settings are still trusted")
	}
}

func TestExposedByNamesOnlyListenersBeyondLoopback(t *testing.T) {
	if why := exposedBy("127.0.0.1:9699", "", "localhost:8080", "[::1]:1"); why != "" {
		t.Errorf("loopback listeners: %q", why)
	}
	for _, addr := range []string{"0.0.0.0:8080", ":8080", "192.0.2.1:8080"} {
		if exposedBy("127.0.0.1:9699", addr) == "" {
			t.Errorf("%s: not reported", addr)
		}
	}
}
