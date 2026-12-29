package doctor

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/portfolioreg"
	"github.com/FreePeak/LeanKG/internal/store"
)

// A project indexed by another LeanKG is not fresh to the fleet check.
func TestFleetIndexOfAnotherVersion(t *testing.T) {
	ctx := context.Background()
	t.Setenv("LEANKG_HOME", t.TempDir())
	t.Setenv("LEANKG_PORTFOLIO_DB", filepath.Join(t.TempDir(), "portfolio.db"))
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.go"), []byte("package a\n\nfunc A() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	st, err := store.OpenBackend(ctx, store.OpenOptions{ProjectDir: dir, Mode: store.RW})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := index.IndexDir(ctx, st, dir); err != nil {
		t.Fatal(err)
	}
	if _, err := store.RefreshInventory(ctx, st); err != nil {
		t.Fatal(err)
	}
	if _, err := portfolioreg.Register(ctx, portfolioreg.Options{}, dir, "a", 1, 1, nil); err != nil {
		t.Fatal(err)
	}
	if err := st.KVSet(ctx, "index", "extractor_version", "41"); err != nil {
		t.Fatal(err)
	}
	got := checkFleet(ctx, nil, Env{Fleet: fleetProbe{opts: portfolioreg.Options{}}})
	if got.Status == StatusPass || !strings.Contains(got.Detail, "built by another LeanKG version, run: leankg index .") {
		t.Fatalf("%+v", got)
	}
}

// Nor to the check of the project itself.
func TestDoctorIndexOfAnotherVersion(t *testing.T) {
	ctx := context.Background()
	t.Setenv("LEANKG_HOME", t.TempDir())
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.go"), []byte("package a\n\nfunc A() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	st, err := store.OpenBackend(ctx, store.OpenOptions{ProjectDir: dir, Mode: store.RW})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := index.IndexDir(ctx, st, dir); err != nil {
		t.Fatal(err)
	}
	if err := st.KVSet(ctx, "index", "extractor_version", "41"); err != nil {
		t.Fatal(err)
	}
	p, err := openProbes(ctx, dir, "", "")
	if err != nil {
		t.Fatal(err)
	}
	got := checkIndexFreshness(ctx, p, Env{ProjectRoot: dir, DiskFiles: []string{"a.go"}})
	if got.Status != StatusWarn || !strings.Contains(got.Detail, "built by another LeanKG version, run: leankg index .") {
		t.Fatalf("%+v", got)
	}
}
