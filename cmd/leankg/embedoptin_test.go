package main

import (
	"context"
	"io"
	"net"
	"os"
	"path/filepath"
	"testing"

	"github.com/FreePeak/LeanKG/internal/embed/embedtest"
)

// fakeLlamaServer puts a llama-server on PATH that only records being started,
// with no embedding provider configured. started also forgets the record.
func fakeLlamaServer(t *testing.T) (started func() bool) {
	t.Helper()
	embedtest.Clear(t)
	bin := t.TempDir()
	marker := filepath.Join(bin, "started")
	if err := os.WriteFile(filepath.Join(bin, "llama-server"), []byte("#!/bin/sh\n: > "+marker+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	// A port that was just free: the default one could hold a real sidecar.
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, port, _ := net.SplitHostPort(l.Addr().String())
	_ = l.Close()
	t.Setenv("LEANKG_EMBED_SIDECAR_PORT", port)
	return func() bool { return os.Remove(marker) == nil }
}

// TestModelServerStartsOnlyWhenAskedFor: no command starts llama-server unless
// --embed or a configured provider asks for embeddings, and --no-embed wins.
func TestModelServerStartsOnlyWhenAskedFor(t *testing.T) {
	for _, tc := range []struct {
		name     string
		provider string
		args     []string
		want     bool
	}{
		{name: "index", args: []string{"index", "."}},
		{name: "index auto", args: []string{"index", "--auto", "."}},
		{name: "index hook", args: []string{"index", "--hook", "."}},
		{name: "refresh", args: []string{"refresh"}},
		{name: "serve", args: []string{"serve", "--stdio"}},
		{name: "query", args: []string{"query", "--action", "semantic", "--query", "A"}},
		{name: "setup index", args: []string{"setup", "--index"}},
		{name: "no-embed beats embed", args: []string{"index", "--embed", "--no-embed", "."}},
		{name: "no-embed beats provider", provider: "local", args: []string{"index", "--no-embed", "."}},
		{name: "index --embed", args: []string{"index", "--embed", "."}, want: true},
		{name: "refresh --embed", args: []string{"refresh", "--embed"}, want: true},
		{name: "index with provider", provider: "local", args: []string{"index", "."}, want: true},
		{name: "refresh with provider", provider: "local", args: []string{"refresh"}, want: true},
		{name: "serve with provider", provider: "local", args: []string{"serve", "--stdio"}, want: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hookEnv(t, "10")
			t.Setenv("LEANKG_HOME", t.TempDir())
			started := fakeLlamaServer(t)
			t.Setenv("LEANKG_EMBED_PROVIDER", tc.provider)
			dir := t.TempDir()
			writeThreeGoFiles(t, dir)
			t.Setenv("LEANKG_PROJECT_DIRS", "")
			if tc.args[0] == "setup" {
				t.Setenv("LEANKG_PROJECT_DIRS", dir)
			}

			stdout, stderr, code := runCLIIn(t, dir, tc.args...)
			if code != 0 && tc.args[0] != "query" {
				t.Fatalf("exit %d\nstdout: %s\nstderr: %s", code, stdout, stderr)
			}
			if got := started(); got != tc.want {
				t.Fatalf("llama-server started = %v, want %v\nstdout: %s\nstderr: %s", got, tc.want, stdout, stderr)
			}
		})
	}
}

// TestSetupPipelineEmbedsOnlyWhenAskedFor covers the LEANKG_SETUP=1 pipeline of
// serve, which runs the embed stage without a flag.
func TestSetupPipelineEmbedsOnlyWhenAskedFor(t *testing.T) {
	hookEnv(t, "10")
	t.Setenv("LEANKG_HOME", t.TempDir())
	started := fakeLlamaServer(t)
	dir := t.TempDir()
	writeThreeGoFiles(t, dir)

	_ = cliStages{out: io.Discard}.EmbedOne(context.Background(), dir)
	if started() {
		t.Fatal("the unasked pipeline started llama-server")
	}
}

// TestStoredVectorsAreNotExtendedUnasked: a store that already holds vectors is
// embedded further only with the opt-in.
func TestStoredVectorsAreNotExtendedUnasked(t *testing.T) {
	hookEnv(t, "10")
	started := fakeLlamaServer(t)
	srv, hits := embedServer(t, 4)
	t.Setenv("LEANKG_EMBED_BASE_URL", srv.URL+"/v1")
	dir := t.TempDir()
	writeThreeGoFiles(t, dir)
	if stdout, stderr, code := runCLIIn(t, dir, "index", dir); code != 0 || hits.Load() == 0 {
		t.Fatalf("exit %d, %d embed requests\nstdout: %s\nstderr: %s", code, hits.Load(), stdout, stderr)
	}
	before, vectors := hits.Load(), vectorCount(t, dir)

	t.Setenv("LEANKG_EMBED_BASE_URL", "")
	if err := os.WriteFile(filepath.Join(dir, "d.go"), []byte("package p\n\nfunc D() int { return 1 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if stdout, stderr, code := runCLIIn(t, dir, "index", dir); code != 0 {
		t.Fatalf("exit %d\nstdout: %s\nstderr: %s", code, stdout, stderr)
	}
	if started() || hits.Load() != before || vectorCount(t, dir) != vectors {
		t.Fatalf("an unasked index embedded: %d new requests", hits.Load()-before)
	}
}
