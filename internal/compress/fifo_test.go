package compress

import (
	"errors"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/FreePeak/LeanKG/internal/pathguard"
)

// A FIFO inside the project passes the path check and would block the read.
func TestReadRefusesAFIFO(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pipe.go")
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []ReadMode{ModeFull, ModeAdaptive} {
		if _, err := New().Reduce(Request{Path: path, Mode: mode}); !errors.Is(err, pathguard.ErrNotRegular) {
			t.Errorf("%v: %v", mode, err)
		}
	}
}
