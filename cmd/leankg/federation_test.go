package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/cliexit"
	"github.com/FreePeak/LeanKG/internal/gitobj/gittest"
	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/store"
)

// TestPushAndPullExitNonZeroWhenTheRemoteRefuses: a rejected push or pull is a
// failed command, not a printed line with exit 0.
func TestPushAndPullExitNonZeroWhenTheRemoteRefuses(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("LEANKG_HOME", t.TempDir())
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "nope", http.StatusUnauthorized)
	}))
	defer remote.Close()

	for name, run := range map[string]func(context.Context, []string) error{"push": cmdPush, "pull": cmdPull} {
		t.Run(name, func(t *testing.T) {
			args := []string{"--remote", remote.URL, "--token", "t", "--project", t.TempDir()}
			if name == "push" {
				args = append(args, "--allow-empty")
			}
			err := run(context.Background(), args)
			var stderr strings.Builder
			if code := cliexit.Finish(err, io.Writer(&stderr)); code != 1 {
				t.Fatalf("%s against a refusing remote exits %d, want 1", name, code)
			}
		})
	}
}

// push names its source from --name, else leankg.yaml, and sends the
// repository's identity, never its URL.
func TestPushSendsTheSourceNameAndIdentity(t *testing.T) {
	gittest.SkipWithoutGit(t)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("HOME", t.TempDir())
	t.Setenv("LEANKG_HOME", t.TempDir())
	var got url.Values
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.URL.Query()
		http.Error(w, "nope", http.StatusUnauthorized)
	}))
	defer remote.Close()
	dir := t.TempDir()
	gittest.Git(t, dir, "init")
	gittest.Git(t, dir, "remote", "add", "origin", "https://u:secret@example.com/org/app.git")
	gittest.WriteFile(t, dir, "leankg.yaml", "federation:\n  name: billing\n")
	for name, extra := range map[string][]string{"billing": nil, "flagged": {"--name", "flagged"}} {
		_ = cmdPush(context.Background(), append([]string{"--remote", remote.URL, "--token", "t", "--project", dir, "--allow-empty"}, extra...))
		if got.Get("service") != name || len(got.Get("identity")) != 64 {
			t.Errorf("sent %v, want service %s and a hashed identity", got, name)
		}
	}
}

// pull downloads first and writes under the index lock, as a received push does.
func TestPullWritesUnderTheIndexLock(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("LEANKG_HOME", t.TempDir())
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"env":"production","service":"s","relationships":[],"elements":[`+
			`{"qualified_name":"a.go::Pulled","element_type":"function","name":"Pulled","file_path":"a.go"}]}`)
	}))
	defer remote.Close()
	prev := pullLockWait
	pullLockWait = 0
	t.Cleanup(func() { pullLockWait = prev })
	dir := t.TempDir()
	args := []string{"--remote", remote.URL, "--token", "t", "--project", dir}
	pulled := func() int {
		t.Helper()
		st, err := openStore(context.Background(), dir, "", store.RO)
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()
		found, err := st.FindExact(context.Background(), "Pulled")
		if err != nil {
			t.Fatal(err)
		}
		return len(found)
	}

	unlock, err := index.TryLock(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := cmdPull(context.Background(), args); err == nil || pulled() != 0 {
		t.Errorf("pull while the lock is held: err %v, %d rows", err, pulled())
	}
	unlock()
	if err := cmdPull(context.Background(), args); err != nil || pulled() != 1 {
		t.Fatalf("pull after the lock was released: err %v, %d rows", err, pulled())
	}
}
