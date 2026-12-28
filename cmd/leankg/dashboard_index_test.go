package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// fakeLeankg is a shell script standing in for the binary the dashboard runs.
func fakeLeankg(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "leankg")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestDashboardIndexRunsAChild(t *testing.T) {
	ctx := context.Background()
	ok := fakeLeankg(t, `[ "$*" = "index --stop-on-eof --rebuild /p" ] || exit 9; echo "indexed /p: files=7 elements=1 "`)
	if n, err := childIndex(ok, "")(ctx, "/p", true); err != nil || n != 7 {
		t.Errorf("files %d, %v", n, err)
	}
	bad := fakeLeankg(t, `echo "index: another LeanKG process is indexing this project" >&2; exit 1`)
	if _, err := childIndex(bad, "")(ctx, "/p", false); err == nil || err.Error() != "another LeanKG process is indexing this project" {
		t.Errorf("reason %v", err)
	}
	// Stopping closes the child's input; the child ends by itself.
	waits := fakeLeankg(t, `cat >/dev/null; echo "stopped between directories" >&2; exit 1`)
	stop, cancel := context.WithCancel(ctx)
	time.AfterFunc(200*time.Millisecond, cancel)
	if _, err := childIndex(waits, "")(stop, "/p", false); err == nil || err.Error() != "stopped between directories" {
		t.Errorf("stop %v", err)
	}
}
