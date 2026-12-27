package main

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/FreePeak/LeanKG/internal/setupcfg"
	"github.com/FreePeak/LeanKG/internal/store"
)

// serveEnv clears what decides a serve's trust, gate and store.
func serveEnv(t *testing.T) {
	t.Helper()
	for _, k := range []string{"HOME", "LEANKG_HOME", "CLAUDE_CONFIG_DIR"} {
		t.Setenv(k, t.TempDir())
	}
	for _, k := range []string{setupcfg.NoRepoExecEnv, setupcfg.WebhookSecretEnv, setupcfg.ServeSetupEnv, setupcfg.TrustRepoEnv,
		"LEANKG_PROJECT_DIRS", "LEANKG_TOKEN_ADMIN", "LEANKG_TOKEN_CONTRIBUTOR", "LEANKG_TOKEN_VIEWER",
		store.StandalonePathEnv, "LEANKG_PG_URL"} {
		t.Setenv(k, "")
	}
}

// startServe runs serve over REST on loopback for dir until the test ends. It
// returns serve's error when serve stops before it listens.
func startServe(t *testing.T, dir string, extra ...string) error {
	t.Helper()
	addr := "127.0.0.1:" + freePortStr(t)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- serve(ctx, append([]string{"--project", dir, "--rest", addr}, extra...)) }()
	stop := func() error { cancel(); return <-done }
	client := &http.Client{Timeout: time.Second}
	deadline := time.After(30 * time.Second)
	for {
		if res, err := client.Get("http://" + addr + "/health"); err == nil {
			res.Body.Close()
			t.Cleanup(func() {
				if err := stop(); err != nil {
					t.Errorf("serve: %v", err)
				}
			})
			return nil
		}
		select {
		case err := <-done:
			cancel()
			if err == nil {
				t.Fatal("serve returned before it listened, without an error")
			}
			return err
		case <-deadline:
			_ = stop()
			t.Fatal("serve did not come up")
		case <-time.After(20 * time.Millisecond):
		}
	}
}

// serveInProcess is startServe for a fresh project that must come up. It
// returns the project.
func serveInProcess(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Cleanup(func() { // runs after serve has returned
		if why := setupcfg.Distrust(dir); why != "" && setupcfg.RepoExecForbidden() == "" {
			t.Errorf("after serve returned: still distrusted: %s", why)
		}
	})
	if err := startServe(t, dir); err != nil {
		t.Fatalf("serve: %v", err)
	}
	return dir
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
			serveEnv(t)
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
	serveEnv(t)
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
