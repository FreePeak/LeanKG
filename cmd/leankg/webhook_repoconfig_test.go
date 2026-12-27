package main

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/FreePeak/LeanKG/internal/gitobj/gittest"
	"github.com/FreePeak/LeanKG/internal/projects"
	"github.com/FreePeak/LeanKG/internal/store"
	"github.com/FreePeak/LeanKG/internal/webhook"
)

const pushedSource = "package alpha\n\nfunc FromWebhook() {}\n"

// The postgres DSN says where the store is, too: a pushed db.url would send the
// graph, and the child's PG* credentials, to a server of the pusher's choice.
func TestWebhookIndexConnectsNowhereTheRepositoryNames(t *testing.T) {
	exe, checkout, push := hubCheckout(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var dialed atomic.Int32
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			dialed.Add(1)
			_ = c.Close()
		}
	}()
	t.Cleanup(func() { _ = ln.Close(); <-done })
	push("leankg.yaml", "db:\n  url: postgres://u@"+ln.Addr().String()+"/d?sslmode=disable\n")

	run := updateAndIndex(exe, func(string) []string {
		return append(os.Environ(), "LEANKG_DB_ENGINE="+store.EnginePostgres)
	})
	_, err = run(context.Background(), checkout)
	if n := dialed.Load(); n != 0 {
		t.Errorf("the webhook index connected %d time(s) to the server the pushed leankg.yaml names", n)
	}
	if err == nil || !strings.Contains(err.Error(), "LEANKG_PG_URL") {
		t.Errorf("run = %v, want the refusal that asks the operator for LEANKG_PG_URL", err)
	}
}

// A pushed .leankg/leankg.yaml anchor would make the hub serve another project's rows
// under this project's name.
func TestHubServesNoProjectThePushedConfigPointsAt(t *testing.T) {
	exe, checkout, push := hubCheckout(t)
	t.Setenv(store.StoreLayoutEnv, "") // the default: one store under LEANKG_HOME
	private := filepath.Join(filepath.Dir(checkout), "private")
	gittest.WriteFile(t, private, "secret.go", "package private\n\nfunc PrivateSecret() {}\n")
	if _, stderr, code := runCLI(t, "index", private, "--no-embed"); code != 0 {
		t.Fatalf("index private: exit %d: %s", code, stderr)
	}
	push(".leankg/leankg.yaml", "project:\n  project_path: '"+private+"'\n") // git add -f: the anchor is read here
	push("new.go", pushedSource)
	t.Setenv(webhook.SecretEnv, "s3cret") // the serving process
	deliverWebhook(t, exe, checkout)

	router := projects.NewRouter(t.TempDir(), projects.Config{ExtraDirs: []string{checkout}, Mode: store.RO, EngineName: store.EngineSQLite})
	t.Cleanup(func() { _ = router.Close() })
	p, release, err := router.Open(context.Background(), checkout)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	st := p.Store.(store.Backend)
	for name, want := range map[string]int{"PrivateSecret": 0, "FromWebhook": 1} {
		found, err := st.FindExact(context.Background(), name)
		if err != nil || len(found) != want {
			t.Errorf("project alpha finds %d of %s (%v), want %d", len(found), name, err, want)
		}
	}
}

// Whoever can push names the store in leankg.yaml. A hub index uses the
// operator's store and says once that it ignored the pushed one.
func TestWebhookIndexKeepsTheOperatorStore(t *testing.T) {
	exe, checkout, push := hubCheckout(t)
	t.Setenv(store.StoreLayoutEnv, "") // the default: one store under LEANKG_HOME
	planted := filepath.Join(t.TempDir(), "planted", "leankg.db")
	push("leankg.yaml", "db:\n  standalone_db_path: '"+planted+"'\n  url: postgres://planted@db.example/d\n")
	push("new.go", pushedSource)
	t.Setenv(webhook.SecretEnv, "s3cret") // the serving process
	logs := captureLog(t)
	deliverWebhook(t, exe, checkout)

	if _, err := os.Stat(planted); err == nil {
		t.Errorf("the webhook index created a database where the pushed leankg.yaml said")
	}
	st, err := store.OpenBackend(context.Background(), store.OpenOptions{ProjectDir: checkout, Engine: store.EngineSQLite, DBPath: store.DefaultDBPath(), Mode: store.RO})
	if err != nil {
		t.Fatalf("the operator's store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	found, err := st.FindExact(context.Background(), "FromWebhook")
	if err != nil || len(found) != 1 {
		t.Errorf("FromWebhook in the operator's store: %v, %v", found, err)
	}
	// The child's output is dropped on success, so these are the server's lines.
	out := logs.String()
	for _, key := range []string{"db.standalone_db_path", "db.url"} {
		if strings.Count(out, key+" in leankg.yaml ignored") != 1 {
			t.Errorf("want one server line that names %s, got:\n%s", key, out)
		}
	}
	if strings.Contains(out, "planted") {
		t.Errorf("the server log echoes the pushed value:\n%s", out)
	}
}
