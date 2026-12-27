package index

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/FreePeak/LeanKG/internal/store"
)

// dieOnPackageRead fails the first read of a package record, which is after the
// run has dropped its deleted files and before it looks at their directories.
type dieOnPackageRead struct {
	store.Backend
	armed bool
}

func (s *dieOnPackageRead) KVGet(ctx context.Context, namespace, key string) (string, bool, error) {
	if s.armed && namespace == pkgImportsKV {
		s.armed = false
		return "", false, errors.New("killed")
	}
	return s.Backend.KVGet(ctx, namespace, key)
}

// A run that stops after it removed deleted files is repaired by the next one:
// the package of a removed directory goes too.
func TestRunAfterAStopRemovesTheGonePackage(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	for rel, body := range map[string]string{
		"go.mod":     "module example.com/m\n\ngo 1.24\n",
		"gone/g.go":  "package gone\n\nfunc G() {}\n",
		"app/app.go": "package app\n\nfunc Run() {}\n",
	} {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	opened, err := store.OpenBackend(ctx, store.OpenOptions{DBPath: filepath.Join(t.TempDir(), "s.db"), Mode: store.RW})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = opened.Close() })
	if err := opened.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	st := &dieOnPackageRead{Backend: opened}
	if _, err := IndexDir(ctx, st, dir); err != nil {
		t.Fatal(err)
	}
	if els, err := opened.ElementsInFile(ctx, "gone"); err != nil || len(els) != 1 {
		t.Fatalf("package of gone/ after the first run = %v, %v", els, err)
	}

	if err := os.RemoveAll(filepath.Join(dir, "gone")); err != nil {
		t.Fatal(err)
	}
	st.armed = true
	if _, err := IndexDir(ctx, st, dir); err == nil {
		t.Fatal("the stopped run reported no error")
	}
	if _, err := IndexDir(ctx, st, dir); err != nil {
		t.Fatal(err)
	}
	if els, err := opened.ElementsInFile(ctx, "gone"); err != nil || len(els) != 0 {
		t.Errorf("package of the removed directory stayed: %v, %v", els, err)
	}
}
