package core

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/federation"
	"github.com/FreePeak/LeanKG/internal/flock"
)

func holdIndexLock(t *testing.T, dir string) func() {
	t.Helper()
	unlock, err := flock.TryLock(filepath.Join(dir, ".leankg", "index.lock"))
	if err != nil {
		t.Fatal(err)
	}
	return unlock
}

// While another writer holds the index lock, an import gives up after its bound
// with an error that says why, and IndexDir does not wait at all. Neither writes.
func TestIndexingWaitsForNoSecondWriter(t *testing.T) {
	t.Setenv("LEANKG_HOME", t.TempDir())
	dir := writeProject(t)
	e := engineAt(t, dir)
	if err := os.MkdirAll(filepath.Join(dir, ".leankg"), 0o755); err != nil {
		t.Fatal(err)
	}
	prev := importLockWait
	importLockWait = 0
	t.Cleanup(func() { importLockWait = prev })
	unlock := holdIndexLock(t, dir)
	ctx := context.Background()

	_, err := e.Import(ctx, ImportRequest{Action: "repo", Path: "."})
	// Import scrubs server paths out of its errors, so only the text survives.
	if err == nil || !strings.Contains(err.Error(), "another index of this project is still running") {
		t.Fatalf("import while the lock is held: %v", err)
	}
	if _, err := e.IndexDir(ctx, dir, nil); !errors.Is(err, flock.ErrHeld) {
		t.Fatalf("IndexDir while the lock is held: %v", err)
	}
	if n := count(t, e); n != 0 {
		t.Fatalf("%d elements written while the lock was held", n)
	}

	unlock()
	if _, err := e.Import(ctx, ImportRequest{Action: "repo", Path: "."}); err != nil {
		t.Fatalf("import after the lock was released: %v", err)
	}
}

// A push and its commit write the graph too: while an index run holds the lock
// they give up after the same bound, and nothing is written or removed.
func TestFederationWritesTakeTheIndexLock(t *testing.T) {
	t.Setenv("LEANKG_HOME", t.TempDir())
	dir := writeProject(t)
	e := engineAt(t, dir)
	if err := os.MkdirAll(filepath.Join(dir, ".leankg"), 0o755); err != nil {
		t.Fatal(err)
	}
	prev := importLockWait
	importLockWait = 0
	t.Cleanup(func() { importLockWait = prev })
	h := e.FederationReceiver()
	post := func(path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, path, strings.NewReader(body)))
		return rec
	}
	push := `{"env":"local","service":"svc","elements":[{"qualified_name":"a.go::A","element_type":"function","name":"A","file_path":"a.go"}],"relationships":[]}`
	commit := `{"service":"svc","push_id":"z","files":["a.go"]}`

	unlock := holdIndexLock(t, dir)
	for path, body := range map[string]string{federation.PushPath: push, federation.CommitPath: commit} {
		if rec := post(path, body); rec.Code != http.StatusServiceUnavailable {
			t.Errorf("%s while the lock is held: %d %s", path, rec.Code, rec.Body)
		}
	}
	if n := count(t, e); n != 0 {
		t.Fatalf("%d elements written while the lock was held", n)
	}

	unlock()
	if rec := post(federation.PushPath, push); rec.Code != http.StatusOK {
		t.Fatalf("push after the lock was released: %d %s", rec.Code, rec.Body)
	}
	if n := count(t, e); n != 1 {
		t.Fatalf("elements after the push = %d, want 1", n)
	}
}

// Only a held lock means another run is going. Any other lock failure is
// reported as it is, so a retry is not advised for a permission problem.
func TestImportReportsLockFailureAsItIs(t *testing.T) {
	t.Setenv("LEANKG_HOME", t.TempDir())
	dir := writeProject(t)
	e := engineAt(t, dir)
	// A directory where the lock file belongs: the open fails, nobody holds it.
	if err := os.MkdirAll(filepath.Join(dir, ".leankg", "index.lock"), 0o755); err != nil {
		t.Fatal(err)
	}
	_, err := e.Import(context.Background(), ImportRequest{Action: "repo", Path: "."})
	if err == nil || !strings.Contains(err.Error(), "index.lock") || strings.Contains(err.Error(), "still running") {
		t.Fatalf("import with an unusable lock file: %v", err)
	}
}
