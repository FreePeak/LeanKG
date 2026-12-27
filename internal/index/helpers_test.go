package index

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/FreePeak/LeanKG/internal/store"
)

// extractAs extracts one file's content as lang under a background context
// and fails the test if extraction is cancelled.
func extractAs(t *testing.T, rel string, src []byte, lang string) fileElements {
	t.Helper()
	fe, err := extractFileAs(context.Background(), rel, src, lang)
	if err != nil {
		t.Fatalf("extractFileAs(%s): %v", rel, err)
	}
	return fe
}

// extractFile extracts one file's content, tagging it with the legacy static
// extension->language map.
func extractFile(t *testing.T, rel string, src []byte) fileElements {
	t.Helper()
	return extractAs(t, rel, src, extLang[extOf(rel)])
}

// writeTree writes files (repo-relative path -> content) under a fresh dir.
func writeTree(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for rel, body := range files {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// newParityStore opens a migrated store under its own temp directory.
func newParityStore(t *testing.T) store.Backend {
	t.Helper()
	dbDir := t.TempDir()
	st, err := store.OpenBackend(context.Background(), store.OpenOptions{DBPath: filepath.Join(dbDir, "leankg.db"), Mode: store.RW})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	return st
}

func index(t *testing.T, st store.Backend, dir string) Result {
	t.Helper()
	res, err := IndexDir(context.Background(), st, dir)
	if err != nil {
		t.Fatalf("IndexDir: %v", err)
	}
	return res
}

// mustFind asserts exactly one element with the given qualified name and
// returns it.
func mustFind(t *testing.T, st store.Backend, qn string) store.Element {
	t.Helper()
	els, err := st.FindExact(context.Background(), qn)
	if err != nil {
		t.Fatal(err)
	}
	if len(els) != 1 {
		t.Fatalf("FindExact(%q): got %d elements, want 1", qn, len(els))
	}
	return els[0]
}
