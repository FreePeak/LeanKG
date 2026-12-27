package main

import (
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/gitobj/gittest"
)

// recordingSidecar makes the local provider spawn a script that only leaves a
// marker behind, and reports whether it ran.
func recordingSidecar(t *testing.T) (spawned func() bool) {
	t.Helper()
	tmp := t.TempDir()
	marker := filepath.Join(tmp, "spawned")
	script := filepath.Join(tmp, "sidecar.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\ntouch "+marker+"\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	// A port that was just free: a fixed default could adopt a real sidecar.
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, port, _ := net.SplitHostPort(l.Addr().String())
	_ = l.Close()
	t.Setenv("LEANKG_EMBED_PROVIDER", "local")
	t.Setenv("LEANKG_EMBED_BASE_URL", "")
	t.Setenv("LEANKG_EMBED_MODEL", "")
	t.Setenv("LEANKG_EMBED_SIDECAR_CMD", script)
	t.Setenv("LEANKG_EMBED_SIDECAR_ARGS", "--embeddings")
	t.Setenv("LEANKG_EMBED_SIDECAR_PORT", port)
	return func() bool { _, err := os.Stat(marker); return err == nil }
}

// TestIndexEmbedConfigGate: "embed" in config.json gates every index path, the
// project file over $LEANKG_HOME's, and a skip names the file that decided it.
func TestIndexEmbedConfigGate(t *testing.T) {
	const off, on = `{"embed": false}`, `{"embed": true}`
	// What earlier releases wrote on every index, without being asked.
	const invented = `{"embed": false, "setup": "auto"}`
	for _, tc := range []struct {
		name, project, home string
		args                []string
		offBy               string // "project", "home" or "" for embed on
	}{
		{name: "project off", project: off, offBy: "project"},
		{name: "home off", home: off, offBy: "home"},
		{name: "project off beats home on", project: off, home: on, offBy: "project"},
		{name: "project on beats home off", project: on, home: off},
		{name: "hook", project: off, args: []string{"--hook"}, offBy: "project"},
		{name: "chosen next to setup", project: `{"embed": false, "setup": "auto", "config_version": 2}`, offBy: "project"},
		{name: "invented project value", project: invented},
		{name: "invented home value", home: invented},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hookEnv(t, "10")
			t.Setenv("LEANKG_HOME", t.TempDir())
			dir := t.TempDir()
			writeThreeGoFiles(t, dir)
			files := map[string]string{
				"project": filepath.Join(dir, ".leankg", "config.json"),
				"home":    filepath.Join(os.Getenv("LEANKG_HOME"), "config.json"),
			}
			for name, body := range map[string]string{"project": tc.project, "home": tc.home} {
				if body != "" {
					gittest.WriteFile(t, filepath.Dir(files[name]), "config.json", body)
				}
			}
			spawned := recordingSidecar(t)
			if tc.args != nil {
				// The hook attaches instead of spawning.
				srv, hits := embedServer(t, 4)
				t.Setenv("LEANKG_EMBED_BASE_URL", srv.URL+"/v1")
				defer func() {
					if n := hits.Load(); n != 0 {
						t.Errorf("provider contacted %d time(s)", n)
					}
				}()
			}
			// Twice: the first run rewrites the project file.
			for range 2 {
				stdout, stderr, code := runCLIIn(t, dir, append([]string{"index", dir}, tc.args...)...)
				if code != 0 {
					t.Fatalf("exit %d\nstdout: %s\nstderr: %s", code, stdout, stderr)
				}
				if tc.offBy == "" {
					if !spawned() {
						t.Fatalf("embed is on, the provider was not started:\n%s%s", stdout, stderr)
					}
					continue
				}
				if spawned() {
					t.Fatalf("provider spawned with embed off:\n%s", stdout)
				}
				path, err := filepath.EvalSymlinks(files[tc.offBy])
				if err != nil {
					t.Fatal(err)
				}
				line := "embed skipped: turned off by "
				if !strings.Contains(stdout, line+path+"\n") && !strings.Contains(stdout, line+files[tc.offBy]+"\n") {
					t.Fatalf("stdout does not name %s:\n%s", files[tc.offBy], stdout)
				}
			}
		})
	}
}

// TestRefreshEmbedConfigGate: refresh honours the same key, and `setup --embed`,
// which asks for embedding by name, does not.
func TestRefreshEmbedConfigGate(t *testing.T) {
	hookEnv(t, "10")
	t.Setenv("LEANKG_HOME", t.TempDir())
	dir := t.TempDir()
	writeThreeGoFiles(t, dir)
	gittest.WriteFile(t, filepath.Join(dir, ".leankg"), "config.json", `{"embed": false}`)
	spawned := recordingSidecar(t)

	stdout, stderr, code := runCLIIn(t, dir, "refresh")
	if code != 0 || spawned() || !strings.Contains(stdout, "Embedding skipped: turned off by ") {
		t.Fatalf("refresh exit %d, spawned %v\nstdout: %s\nstderr: %s", code, spawned(), stdout, stderr)
	}
	_, stderr, _ = runCLIWith(t, dir, []string{"LEANKG_PROJECT_DIRS=" + dir}, "setup", "--embed")
	if !spawned() {
		t.Fatalf("setup --embed must embed:\n%s", stderr)
	}
}

// TestIndexNothingToEmbedStartsNoSidecar: an empty backlog starts no sidecar,
// and a changed sidecar command line (a model change) still starts it.
func TestIndexNothingToEmbedStartsNoSidecar(t *testing.T) {
	hookEnv(t, "10")
	t.Setenv("LEANKG_HOME", t.TempDir())
	spawned := recordingSidecar(t)

	index := func(dir string) string {
		t.Helper()
		stdout, stderr, code := runCLIIn(t, dir, "index", dir)
		if code != 0 {
			t.Fatalf("exit %d\nstdout: %s\nstderr: %s", code, stdout, stderr)
		}
		return stdout
	}
	if out := index(t.TempDir()); spawned() || !strings.Contains(out, "\nembedded 0 elements (0 failed)") {
		t.Fatalf("empty index: spawned %v\n%s", spawned(), out)
	}

	// A running sidecar on the configured port is adopted for the first build.
	fake, _ := embedServer(t, 4)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			return
		}
		fake.Config.Handler.ServeHTTP(w, r)
	}))
	defer up.Close()
	u, _ := url.Parse(up.URL)
	t.Setenv("LEANKG_EMBED_SIDECAR_PORT", u.Port())
	t.Setenv("LEANKG_EMBED_DIMS", "4")
	dir := t.TempDir()
	writeThreeGoFiles(t, dir)
	if out := index(dir); !strings.Contains(out, "\nembedded 3 elements (0 failed)") {
		t.Fatalf("first build:\n%s", out)
	}
	up.Close()

	if out := index(dir); spawned() || !strings.Contains(out, "\nembedded 0 elements (0 failed)") {
		t.Fatalf("nothing to embed: spawned %v\n%s", spawned(), out)
	}
	t.Setenv("LEANKG_EMBED_SIDECAR_ARGS", "-m other.gguf --embeddings")
	if out := index(dir); !spawned() {
		t.Fatalf("a changed sidecar command line must start it:\n%s", out)
	}
}
