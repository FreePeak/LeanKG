package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/errs"
)

// TestMissingStoreSaysWhatToRun: contract point 6. Nothing indexed yet is the
// caller's to repair, so it carries a code, the cause and the fix.
func TestMissingStoreSaysWhatToRun(t *testing.T) {
	path := filepath.Join(t.TempDir(), "leankg.db")
	_, err := OpenBackend(context.Background(), OpenOptions{ProjectDir: t.TempDir(), Engine: EngineSQLite, DBPath: path, Mode: RO})
	var coded *errs.Error
	if !errors.As(err, &coded) || coded.Code() != errs.ProjectNotInitialized.Code {
		t.Fatalf("err = %v, want %s", err, errs.ProjectNotInitialized.Code)
	}
	// The sweep of vanished projects and `serve` tell "no store" by this.
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("err = %v, want it to wrap os.ErrNotExist", err)
	}
	if !strings.Contains(coded.Cause, path) || !strings.Contains(coded.Fix, "leankg index <dir>") {
		t.Fatalf("cause %q fix %q: want the store path and `leankg index <dir>`", coded.Cause, coded.Fix)
	}
}
