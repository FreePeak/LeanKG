package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// slowChild is a child that needs 300 ms to end after it is told to stop. marks
// holds "started" while it runs and "ended" once it has.
func slowChild(t *testing.T) (marks string) {
	t.Helper()
	marks = t.TempDir()
	exe := fakeLeankg(t, `touch "`+marks+`/started"; cat >/dev/null; sleep 0.3; touch "`+marks+`/ended"; echo '{}'`)
	real := indexExe
	indexExe = func() (string, error) { return exe, nil }
	t.Cleanup(func() { indexExe = real })
	return marks
}

func awaitFile(t *testing.T, path string) {
	t.Helper()
	for start := time.Now(); ; time.Sleep(5 * time.Millisecond) {
		if _, err := os.Stat(path); err == nil {
			return
		}
		if time.Since(start) > 30*time.Second {
			t.Fatalf("%s never appeared", path)
		}
	}
}

func servedRepo(t *testing.T) string {
	t.Helper()
	serveEnv(t)
	t.Setenv("LEANKG_SKIP_FRESHNESS_CHECK", "")
	t.Setenv("LEANKG_SETUP_MODE", "auto")
	dir := writeSourceTree(t, 1)
	if err := errors.Join(os.Mkdir(dir+"/.leankg", 0o755), os.Mkdir(dir+"/.git", 0o755)); err != nil {
		t.Fatal(err)
	}
	return dir
}

// startStopped serves dir with args and returns a func that stops the server
// and waits for it to return.
func startStopped(t *testing.T, args ...string) (stop func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- serve(ctx, args) }()
	stopped := false
	stop = func() {
		if stopped {
			return
		}
		stopped = true
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("serve: %v", err)
			}
		case <-time.After(60 * time.Second):
			t.Fatal("serve did not return")
		}
	}
	t.Cleanup(stop)
	return stop
}

func wantEnded(t *testing.T, marks string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(marks, "ended")); err != nil {
		t.Errorf("serve returned while its index child still ran: %v", err)
	}
}

func TestServeWaitsForItsAutomaticIndex(t *testing.T) {
	dir := servedRepo(t)
	marks := slowChild(t)
	stop := startStopped(t, "--project", dir, "--rest", "127.0.0.1:"+freePortStr(t))
	awaitFile(t, filepath.Join(marks, "started"))
	stop()
	wantEnded(t, marks)
}

func TestServeWaitsForAnImportOverHTTP(t *testing.T) {
	dir := servedRepo(t)
	t.Setenv("LEANKG_SKIP_FRESHNESS_CHECK", "1") // the import is the only run
	marks := slowChild(t)
	addr := "127.0.0.1:" + freePortStr(t)
	stop := startStopped(t, "--project", dir, "--rest", addr)
	answered := make(chan struct{})
	go func() {
		defer close(answered)
		for range 500 { // until the server listens
			res, err := http.Post("http://"+addr+"/api/v1/import", "application/json", strings.NewReader(`{"action":"repo","path":"."}`))
			if err == nil {
				res.Body.Close()
				return
			}
			if !strings.Contains(err.Error(), "refused") {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()
	awaitFile(t, filepath.Join(marks, "started"))
	stop() // the drain runs out: the import is still in flight
	wantEnded(t, marks)
	<-answered
}

func TestServeWaitsForAnImportOverStdio(t *testing.T) {
	dir := servedRepo(t)
	t.Setenv("LEANKG_SKIP_FRESHNESS_CHECK", "1")
	marks := slowChild(t)
	inR, inW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	outR, outW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	in, out := os.Stdin, os.Stdout
	os.Stdin, os.Stdout = inR, outW
	t.Cleanup(func() {
		os.Stdin, os.Stdout = in, out
		_, _ = inW.Close(), outW.Close()
	})
	go func() { _, _ = io.Copy(io.Discard, outR) }()
	stop := startStopped(t, "--project", dir, "--stdio")
	_, err = io.WriteString(inW, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"0"}}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"import","arguments":{"action":"repo","path":"."}}}
`)
	if err != nil {
		t.Fatal(err)
	}
	awaitFile(t, filepath.Join(marks, "started"))
	stop()
	wantEnded(t, marks)
}
