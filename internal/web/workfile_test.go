package web

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// A FIFO in the folder would block the read for ever.
func TestFileRefusesAFIFO(t *testing.T) {
	t.Setenv("LEANKG_PROJECT_DIRS", "")
	dir := t.TempDir()
	if err := syscall.Mkfifo(filepath.Join(dir, "pipe.go"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, body := getFileAs(APIHandler(nil, nil, WithProjectDir(dir)), "pipe.go", nil)
	if code == http.StatusOK || !strings.Contains(body, "not a regular file") {
		t.Errorf("%d %s", code, body)
	}
}

// The service scan reads no link and no FIFO of the folder.
func TestServiceTopologyReadsRegularFilesOnly(t *testing.T) {
	dir, out := fileProject(t, map[string]string{
		"a/.git/HEAD": "x", "b/.git/HEAD": "x", "c/.git/HEAD": "x",
		"a/real.yaml": "url: dns:///c\n",
	}), fileProject(t, map[string]string{"out.yaml": "url: dns:///b\n"})
	if err := os.Symlink(filepath.Join(out, "out.yaml"), filepath.Join(dir, "a", "link.yaml")); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(dir, "a", "pipe.yaml"), 0o600); err != nil {
		t.Fatal(err)
	}
	topo, err := extractServiceTopology(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(topo.Relationships) != 1 || topo.Relationships[0].TargetID != "service:c" {
		t.Errorf("relationships = %+v", topo.Relationships)
	}
}
