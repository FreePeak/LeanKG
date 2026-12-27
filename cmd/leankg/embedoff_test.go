package main

import (
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// TestEmbedFalseKeepsRecallAwayFromTheProvider pins that "embed": false means
// no request contacts a provider, memory recall included: a serve started with
// LEANKG_EMBED_PROVIDER and an endpoint that never answers must not open one
// connection to it.
func TestEmbedFalseKeepsRecallAwayFromTheProvider(t *testing.T) {
	home := t.TempDir()
	t.Setenv("LEANKG_HOME", home)
	t.Setenv("HOME", t.TempDir())
	if err := os.WriteFile(filepath.Join(home, "config.json"), []byte(`{"embed": false, "config_version": 2}`), 0o600); err != nil {
		t.Fatal(err)
	}

	stuck, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer stuck.Close()
	var dials atomic.Int32
	go func() {
		var held []net.Conn // accepted and never answered
		defer func() {
			for _, c := range held {
				_ = c.Close()
			}
		}()
		for {
			c, err := stuck.Accept()
			if err != nil {
				return
			}
			dials.Add(1)
			held = append(held, c)
		}
	}()

	bin := buildLeanKG(t)
	proj := seedProject(t)
	free := func() string {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer l.Close()
		return l.Addr().String()
	}
	mcpAddr, restAddr := free(), free()
	cmd := exec.Command(bin, "serve", "--http", mcpAddr, "--rest", restAddr, "--project", proj, "--memory", "--hindsight-compat")
	cmd.Env = append(os.Environ(), "LEANKG_EMBED_PROVIDER=local", "LEANKG_EMBED_BASE_URL=http://"+stuck.Addr().String(), "LEANKG_SETUP=0")
	var logs lockedBuffer
	cmd.Stdout, cmd.Stderr = &logs, &logs
	if err := cmd.Start(); err != nil {
		t.Fatalf("serve: %v", err)
	}
	defer func() {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
	}()

	client := &http.Client{Timeout: 3 * time.Second} // the client that gave up
	post := func(path, body string) (int, string, error) {
		resp, err := client.Post("http://"+restAddr+path, "application/json", strings.NewReader(body))
		if err != nil {
			return 0, "", err
		}
		defer resp.Body.Close()
		b, err := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b), err
	}
	retain := `{"items":[{"content":"We store embeddings in pgvector on Postgres."}]}`
	deadline := time.Now().Add(30 * time.Second)
	for code := 0; code != 200; {
		code, _, err = post("/v1/default/banks/b/memories", retain)
		if code != 200 {
			if time.Now().After(deadline) {
				t.Fatalf("retain never answered 200 (%d, %v):\n%s", code, err, logs.String())
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	code, body, err := post("/v1/default/banks/b/memories/recall", `{"query":"which database holds the embeddings"}`)
	if err != nil || code != 200 || !strings.Contains(body, "pgvector") {
		t.Fatalf("recall = %d %s, %v; output:\n%s", code, body, err, logs.String())
	}
	if n := dials.Load(); n != 0 {
		t.Fatalf("serve contacted the provider %d times with embed false; output:\n%s", n, logs.String())
	}
}
