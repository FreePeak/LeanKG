//go:build !tstree

package index

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/FreePeak/LeanKG/internal/store"
)

// TestIndexSpecialistFilePersists drives the index-integration helper against a
// real store and verifies the claims contract Main wires into indexDir:
// claimed files are persisted with their specialist elements/relationships and
// counted; unclaimed files are left to the generic path.
func TestIndexSpecialistFilePersists(t *testing.T) {
	dir := t.TempDir()
	src, err := os.ReadFile(filepath.Join("testdata", "AndroidManifest.xml"))
	if err != nil {
		t.Fatal(err)
	}
	abs := filepath.Join(dir, "AndroidManifest.xml")
	if err := os.WriteFile(abs, src, 0o644); err != nil {
		t.Fatal(err)
	}

	st, err := store.OpenBackend(context.Background(), store.OpenOptions{DBPath: filepath.Join(t.TempDir(), "leankg.db"), Mode: store.RW})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}

	var res Result
	handled, err := indexSpecialistFile(context.Background(), st, "AndroidManifest.xml", src, int64(len(src)), 1, "hash", &res)
	if err != nil {
		t.Fatal(err)
	}
	if !handled {
		t.Fatal("AndroidManifest.xml should be handled")
	}
	if res.Files != 1 || res.Elements == 0 || res.Relationships == 0 {
		t.Fatalf("result = %+v, want file/element/relationship counts", res)
	}

	els, err := st.FindExact(context.Background(), "__android__activity___MainActivity")
	if err != nil {
		t.Fatal(err)
	}
	if len(els) != 1 || els[0].ElementType != "android_activity" {
		t.Fatalf("persisted activity = %v", els)
	}
	rels, err := st.Outgoing(context.Background(), "AndroidManifest.xml")
	if err != nil {
		t.Fatal(err)
	}
	if len(rels) == 0 {
		t.Fatal("manifest relationships not persisted")
	}
	files, err := st.Files(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0].Path != "AndroidManifest.xml" {
		t.Fatalf("files = %v", files)
	}

	// Unclaimed files report handled=false and write nothing.
	unclaimed, err := indexSpecialistFile(context.Background(), st, "main.go", src, 1, 1, "hash2", &res)
	if err != nil {
		t.Fatal(err)
	}
	if unclaimed {
		t.Fatal("main.go must not be handled by the specialist path")
	}
}

// TestIndexKotlinExtrasPersists drives the Kotlin augmentation helper: a
// .kts build file is not claimed (it routes through the Gradle specialist),
// while a .kt file contributes rooms/hilt/workmanager edges on top of the
// generic extraction.
func TestIndexKotlinExtrasPersists(t *testing.T) {
	dir := t.TempDir()
	src, err := os.ReadFile(filepath.Join("testdata", "MainActivity.kt"))
	if err != nil {
		t.Fatal(err)
	}
	abs := filepath.Join(dir, "MainActivity.kt")
	if err := os.WriteFile(abs, src, 0o644); err != nil {
		t.Fatal(err)
	}

	st, err := store.OpenBackend(context.Background(), store.OpenOptions{DBPath: filepath.Join(t.TempDir(), "leankg.db"), Mode: store.RW})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}

	var res Result
	if err := indexKotlinExtras(context.Background(), st, fileElements{rel: "ui/MainActivity.kt"}, src, &res); err != nil {
		t.Fatal(err)
	}
	if res.Elements == 0 {
		t.Fatal("expected Kotlin extras elements")
	}
	els, err := st.FindExact(context.Background(), "ui/MainActivity.kt::HiltModule:AppModule")
	if err != nil {
		t.Fatal(err)
	}
	if len(els) != 1 {
		t.Fatalf("hilt module not persisted: %v", els)
	}
	rels, err := st.Outgoing(context.Background(), "ui/MainActivity.kt::WorkManager:SyncWorker")
	if err != nil {
		t.Fatal(err)
	}
	_ = rels // worker element has no outgoing edges; the file does.
	fileRels, err := st.Outgoing(context.Background(), "ui/MainActivity.kt")
	if err != nil {
		t.Fatal(err)
	}
	if len(fileRels) == 0 {
		t.Fatal("kotlin extras relationships not persisted")
	}
}

// TestIndexDirSpecialistDoesNotShiftNextRecord: a specialist file that writes
// itself sits beside a generic file in the same directory. The generic file's
// stored record must be its own, so the second run skips it.
func TestIndexDirSpecialistDoesNotShiftNextRecord(t *testing.T) {
	dir := t.TempDir()
	manifest, err := os.ReadFile(filepath.Join("testdata", "AndroidManifest.xml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "AndroidManifest.xml"), manifest, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n\nfunc Main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	st, err := store.OpenBackend(context.Background(), store.OpenOptions{DBPath: filepath.Join(t.TempDir(), "leankg.db"), Mode: store.RW})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}

	index(t, st, dir)
	if res := index(t, st, dir); res.Files != 0 || res.Skipped != 2 {
		t.Fatalf("unchanged rerun: %+v, want Files=0 Skipped=2", res)
	}
}

// TestIndexKotlinExtrasCountsMatchStore: the Kotlin extras of MainActivity.kt
// hold a duplicated worker element and a duplicated inflates_layout edge. The
// per-file counts must equal the rows the store keeps.
func TestIndexKotlinExtrasCountsMatchStore(t *testing.T) {
	src := mustReadFixture(t, "MainActivity.kt")
	st := newParityStore(t)
	var res Result
	if err := indexKotlinExtras(context.Background(), st, fileElements{rel: "ui/MainActivity.kt"}, src, &res); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	els, _ := st.ElementCount(ctx)
	rels, _ := st.RelationshipCount(ctx)
	if res.Elements != els || res.Relationships != rels {
		t.Fatalf("res = %d elements / %d relationships, store = %d / %d", res.Elements, res.Relationships, els, rels)
	}
}

// TestIndexRunKeepsSpecialistEdges is the round trip the per-run orphan sweep
// must not break: a run that changes files writes the Hilt and Gradle
// specialist edges, whose targets are synthetic (not elements, not files), and
// the same run must keep them. The sweep is limited to the Go graph edge types.
func TestIndexRunKeepsSpecialistEdges(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"MainActivity.kt", "build.gradle.kts"} {
		src, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), src, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	st, err := store.OpenBackend(context.Background(), store.OpenOptions{DBPath: filepath.Join(t.TempDir(), "leankg.db"), Mode: store.RW})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := IndexDir(context.Background(), st, dir); err != nil {
		t.Fatal(err)
	}

	rels, err := st.RelationshipsAll(context.Background(), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	for _, rt := range []string{"hilt_injected", "depends_on_module"} {
		if n := countRels(rels, rt); n == 0 {
			t.Fatalf("%s edges after an index run = 0, want > 0 (orphan sweep deleted them)", rt)
		}
	}
}
