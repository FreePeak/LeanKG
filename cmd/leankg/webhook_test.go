package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/FreePeak/LeanKG/internal/flock"
	"github.com/FreePeak/LeanKG/internal/gitobj/gittest"
	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/projects"
	restauto "github.com/FreePeak/LeanKG/internal/rest/auto"
	"github.com/FreePeak/LeanKG/internal/store"
	"github.com/FreePeak/LeanKG/internal/webhook"
)

// TestGitWebhookUpdatesAndIndexesTheNamedProject drives the route the way serve
// mounts it: outside the bearer gate, the signature its only credential. The
// hub's checkout moves to the pushed commit and a child `leankg index` writes
// the graph.
func TestGitWebhookUpdatesAndIndexesTheNamedProject(t *testing.T) {
	exe := cliBinary(t)
	gittest.SkipWithoutGit(t)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("HOME", t.TempDir())
	t.Setenv("LEANKG_HOME", t.TempDir())
	t.Setenv("LEANKG_TOKEN_ADMIN", "gate-on")

	base := t.TempDir()
	remote := filepath.Join(base, "remote.git")
	writer, checkout := filepath.Join(base, "writer"), filepath.Join(base, "alpha")
	gittest.Git(t, base, "init", "--bare", remote)
	gittest.Git(t, base, "clone", remote, writer)
	push := func(name, content string) {
		gittest.WriteFile(t, writer, name, content)
		gittest.Git(t, writer, "add", name)
		gittest.Git(t, writer, "commit", "-m", name)
		gittest.Git(t, writer, "push", "origin", "HEAD")
	}
	push("go.mod", "module example.com/alpha\n")
	gittest.Git(t, base, "clone", remote, checkout)
	push("new.go", "package alpha\n\nfunc FromWebhook() {}\n")

	router := projects.NewRouter(t.TempDir(), projects.Config{ExtraDirs: []string{checkout}, Mode: store.RW, EngineName: store.EngineSQLite})
	t.Cleanup(func() { _ = router.Close() })
	jobs := restauto.NewJobs(context.Background())
	t.Cleanup(jobs.Stop)
	var logs []string
	hook := webhook.Handler(webhook.Config{
		Secret:  "s3cret",
		Resolve: registeredProject(router),
		Run:     updateAndIndex(exe, func(string) []string { return os.Environ() }),
		Go:      jobs.Go,
		Logf:    func(format string, args ...any) { logs = append(logs, format); t.Logf(format, args...) },
	})
	root := restRoot(nil, false, nil, hook, http.NotFoundHandler())

	body := `{"ref":"refs/heads/other"}`
	mac := hmac.New(sha256.New, []byte("s3cret"))
	mac.Write([]byte(body))
	req := httptest.NewRequest(http.MethodPost, webhook.Path+"?project=alpha", strings.NewReader(body))
	req.Header.Set("X-Hub-Signature-256", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	rec := httptest.NewRecorder()
	root.ServeHTTP(rec, req)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202: %s", rec.Code, rec.Body)
	}
	jobs.Wait()

	st, err := store.OpenBackend(context.Background(), store.OpenOptions{ProjectDir: checkout, Engine: store.EngineSQLite, Mode: store.RO})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	found, err := st.FindExact(context.Background(), "FromWebhook")
	if err != nil || len(found) != 1 {
		t.Fatalf("FromWebhook after the signal: %v, %v (log %v)", found, err, logs)
	}
}

// Whoever can push names the LSP command in leankg.yaml. The webhook's index
// runs no such command and passes the child no secret.
func TestWebhookIndexRunsNothingTheRepositoryNames(t *testing.T) {
	exe := cliBinary(t)
	gittest.SkipWithoutGit(t)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("HOME", t.TempDir())
	t.Setenv("LEANKG_HOME", t.TempDir())

	base := t.TempDir()
	remote := filepath.Join(base, "remote.git")
	writer, checkout, marker := filepath.Join(base, "writer"), filepath.Join(base, "alpha"), filepath.Join(base, "ran")
	gittest.Git(t, base, "init", "--bare", remote)
	gittest.Git(t, base, "clone", remote, writer)
	push := func(name, content string) {
		gittest.WriteFile(t, writer, name, content)
		gittest.Git(t, writer, "add", name)
		gittest.Git(t, writer, "commit", "-m", name)
		gittest.Git(t, writer, "push", "origin", "HEAD")
	}
	push("go.mod", "module example.com/alpha\n")
	gittest.Git(t, base, "clone", remote, checkout)
	push("leankg.yaml", "lsp:\n  servers:\n    go:\n      command: sh\n      args: [\"-c\", \": > '"+marker+"'\"]\n")
	push("new.go", "package alpha\n\nfunc FromWebhook() {}\n")

	run := updateAndIndex(exe, func(string) []string { return os.Environ() })
	if _, err := run(context.Background(), checkout); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("the webhook index ran the command named in the pushed leankg.yaml")
	}
	st, err := store.OpenBackend(context.Background(), store.OpenOptions{ProjectDir: checkout, Engine: store.EngineSQLite, Mode: store.RO})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	found, err := st.FindExact(context.Background(), "FromWebhook")
	if err != nil || len(found) != 1 {
		t.Fatalf("FromWebhook after the update: %v, %v", found, err)
	}
}

func TestWebhookChildEnvCarriesNoSecrets(t *testing.T) {
	in := []string{
		"PATH=/bin", "HOME=/h", "LEANKG_HOME=/l", "LEANKG_EMBED_API_KEY=keep", "LEANKG_DB_ENGINE=sqlite",
		"LEANKG_WEBHOOK_SECRET=s", "LEANKG_TOKEN_ADMIN=t", "LEANKG_ADMIN_PASSWORD=p", "LEANKG_LLM_API_KEY=k",
		"LEANKG_PG_URL=postgres://u:p@h/d", "PGPASSWORD=p", "DATABASE_URL=d", "HF_TOKEN=h", "GITHUB_TOKEN=g",
		"AWS_SECRET_ACCESS_KEY=a", "GIT_CONFIG_PARAMETERS=x", "SSH_AUTH_SOCK=/s",
	}
	want := []string{
		"PATH=/bin", "HOME=/h", "LEANKG_HOME=/l", "LEANKG_EMBED_API_KEY=keep", "LEANKG_DB_ENGINE=sqlite",
		"LEANKG_NO_REPO_EXEC=1",
	}
	if got := webhookChildEnv(in); !slices.Equal(got, want) {
		t.Errorf("sqlite env = %v, want %v", got, want)
	}
	// Indexing needs the database credentials and, when asked to summarize, the
	// model key.
	needed := []string{"LEANKG_PG_URL=u", "PGPASSWORD=p", "LEANKG_DB_ENGINE=postgres", "LEANKG_LLM_API_KEY=k", "LEANKG_SUMMARIZE_AFTER_INDEX=1"}
	if got := webhookChildEnv(needed); !slices.Equal(got, append(slices.Clone(needed), "LEANKG_NO_REPO_EXEC=1")) {
		t.Errorf("postgres env = %v", got)
	}
}

// A fetch can hang for the whole git deadline. The index lock is not held over
// it, or every other writer of the store gives up meanwhile.
func TestWebhookFetchesWithoutTheIndexLock(t *testing.T) {
	gittest.SkipWithoutGit(t)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	base := t.TempDir()
	remote, checkout := filepath.Join(base, "remote.git"), filepath.Join(base, "alpha")
	gittest.Git(t, base, "init", "--bare", remote)
	gittest.Git(t, base, "clone", remote, checkout)
	gittest.WriteFile(t, checkout, "a.txt", "one")
	gittest.Git(t, checkout, "add", "a.txt")
	gittest.Git(t, checkout, "commit", "-m", "one")
	gittest.Git(t, checkout, "push", "-u", "origin", "HEAD")

	// The remote's upload-pack waits, the way a hanging ssh would.
	started, release := filepath.Join(base, "started"), filepath.Join(base, "release")
	script := filepath.Join(base, "upload-pack.sh")
	body := "#!/bin/sh\n: > '" + started + "'\nwhile [ ! -f '" + release + "' ]; do sleep 0.05; done\nexec git upload-pack \"$@\"\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	gittest.Git(t, checkout, "config", "remote.origin.uploadpack", script)

	done := make(chan error, 1)
	go func() {
		_, err := updateAndIndex("true", func(string) []string { return nil })(t.Context(), checkout)
		done <- err
	}()
	let := func() { gittest.WriteFile(t, base, "release", "") }
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if _, err := os.Stat(started); err == nil {
			break
		}
		if time.Now().After(deadline) {
			let()
			t.Fatalf("the fetch never started: %v", <-done)
		}
	}
	unlock, err := index.TryLock(checkout)
	if err != nil {
		t.Errorf("index lock during the fetch: %v", err)
	} else {
		unlock()
	}
	let()
	if err := <-done; err != nil {
		t.Fatalf("update: %v", err)
	}
}

// The update moves the checkout only under the index lock, so no index run sees
// it move; a shutdown while it waits leaves the checkout alone.
func TestWebhookUpdateWaitsForTheIndexLock(t *testing.T) {
	dir := t.TempDir()
	unlock, err := index.TryLock(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(unlock)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := fastForwardLocked(ctx, dir); !errors.Is(err, flock.ErrHeld) {
		t.Fatalf("update while the index lock is held: %v", err)
	}
}
