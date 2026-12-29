package main

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A server that stops ends the field child of a question in flight and waits
// for it, as it does its index runs.
func TestServeEndsItsFieldChild(t *testing.T) {
	dir := servedRepo(t)
	t.Setenv("LEANKG_SKIP_FRESHNESS_CHECK", "1")
	for name, src := range map[string]string{"go.mod": "module x\n\ngo 1.24\n", "k.go": "package x\n\ntype K struct{ Field int }\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := cmdIndex(context.Background(), []string{dir, "--no-embed"}); err != nil {
		t.Fatal(err)
	}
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
{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"query","arguments":{"action":"callers","query":"K.Field"}}}
`)
	if err != nil {
		t.Fatal(err)
	}
	awaitFile(t, filepath.Join(marks, "started"))
	start := time.Now()
	stop()
	wantEnded(t, marks)
	// Not waited out to the deadline of the child.
	if took := time.Since(start); took > fieldDeadline/2 {
		t.Errorf("serve took %s to stop", took)
	}
}
