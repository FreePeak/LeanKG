package ccmemory

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/FreePeak/LeanKG/internal/memory"
	"github.com/FreePeak/LeanKG/internal/sessionlink/claudecode"
)

// syntheticIsolated is a fake project path. Its slug is the one Claude Code
// gives a project at that path, and an isolate line marks it.
const syntheticIsolated = "/synthetic/isolated-project"

// writeKindsProject writes one memory file of each kind into the memory dir of slug.
func writeKindsProject(t *testing.T, projects, slug string) {
	t.Helper()
	writeFile(t, memFile(projects, slug, "user-note.md"), "---\ntype: user\n---\nsynthetic user body\n")
	writeFile(t, memFile(projects, slug, "feedback-note.md"), "---\ntype: feedback\n---\nsynthetic feedback body\n")
	writeFile(t, memFile(projects, slug, "project-note.md"), "---\ntype: project\n---\nsynthetic project body\n")
	writeFile(t, memFile(projects, slug, "reference-note.md"), "---\ntype: reference\n---\nsynthetic reference body\n")
}

// isolateSynthetic marks the synthetic project isolated in the exclude file.
func isolateSynthetic(t *testing.T) {
	t.Helper()
	setExcludeFile(t, "isolate "+syntheticIsolated+"\n")
}

// bankRowsOf counts the rows of bank whose stored project is slug.
func bankRowsOf(t *testing.T, mem *memory.Memory, bank, slug string) int {
	t.Helper()
	n := 0
	for _, row := range bankRows(t, mem, bank) {
		if metaString(row, "project") == slug {
			n++
		}
	}
	return n
}

// rowTotal counts every row of bank, including rows that share a document id.
func rowTotal(t *testing.T, mem *memory.Memory, bank string) int {
	t.Helper()
	rows, _, err := mem.List(bank, 0, 0)
	if err != nil {
		t.Fatalf("List(%s): %v", bank, err)
	}
	return len(rows)
}

// reservedIndexCount counts the rows of an index.db table whose bank is under
// the reserved cci- prefix.
func reservedIndexCount(t *testing.T, mem *memory.Memory, table string) int {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(mem.Root(), "index.db"))
	if err != nil {
		t.Fatalf("open index.db: %v", err)
	}
	defer db.Close()
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM ` + table + ` WHERE bank LIKE 'cci-%'`).Scan(&n); err != nil {
		t.Fatalf("count %s rows under cci-: %v", table, err)
	}
	return n
}

// TestSyncIsolatedAllKinds: every kind of an isolated project lands in its
// isolated bank, and no shared or project bank keeps a row of it.
func TestSyncIsolatedAllKinds(t *testing.T) {
	projects, mem := applySetup(t)
	slug := claudecode.Slug(syntheticIsolated)
	writeKindsProject(t, projects, slug)
	isolateSynthetic(t)

	runSync(t, mem, syncOpts(projects, mem))

	if n := len(bankRows(t, mem, IsolatedBank(slug))); n != 4 {
		t.Errorf("isolated bank rows = %d, want 4 (one per kind)", n)
	}
	if n := bankRowsOf(t, mem, GlobalBank, slug); n != 0 {
		t.Errorf("cc-global rows of the isolated project = %d, want 0", n)
	}
	if n := bankRowsOf(t, mem, ProjectBank(slug), slug); n != 0 {
		t.Errorf("cc-p- rows of the isolated project = %d, want 0", n)
	}
}

// TestSyncScopedIsolated: a scoped run (OnlySlug, as the hooks run it) routes
// an isolated project the same way as a full run.
func TestSyncScopedIsolated(t *testing.T) {
	projects, mem := applySetup(t)
	slug := claudecode.Slug(syntheticIsolated)
	writeKindsProject(t, projects, slug)
	isolateSynthetic(t)

	scoped := syncOpts(projects, mem)
	scoped.OnlySlug = slug
	runSync(t, mem, scoped)

	if n := len(bankRows(t, mem, IsolatedBank(slug))); n != 4 {
		t.Errorf("isolated bank rows after a scoped run = %d, want 4", n)
	}
	if n := bankRowsOf(t, mem, GlobalBank, slug); n != 0 {
		t.Errorf("cc-global rows of the isolated project after a scoped run = %d, want 0", n)
	}
}

// TestSyncNormalToIsolatedMoves: a project that becomes isolated has its rows
// moved out of cc-global and cc-p-. The move archives nothing.
func TestSyncNormalToIsolatedMoves(t *testing.T) {
	projects, mem := applySetup(t)
	slug := claudecode.Slug(syntheticIsolated)
	writeKindsProject(t, projects, slug)
	runSync(t, mem, syncOpts(projects, mem))
	if bankRowsOf(t, mem, GlobalBank, slug) != 2 || bankRowsOf(t, mem, ProjectBank(slug), slug) != 2 {
		t.Fatal("setup: the normal sync did not put two rows in cc-global and two in cc-p-")
	}

	isolateSynthetic(t)
	res := runSync(t, mem, syncOpts(projects, mem))

	if res.Upserted != 4 || res.Deleted != 4 {
		t.Errorf("move: upserted %d deleted %d, want 4 and 4", res.Upserted, res.Deleted)
	}
	if n := bankRowsOf(t, mem, GlobalBank, slug); n != 0 {
		t.Errorf("cc-global rows after the move = %d, want 0", n)
	}
	if n := bankRowsOf(t, mem, ProjectBank(slug), slug); n != 0 {
		t.Errorf("cc-p- rows after the move = %d, want 0", n)
	}
	if n := len(bankRows(t, mem, IsolatedBank(slug))); n != 4 {
		t.Errorf("isolated bank rows after the move = %d, want 4", n)
	}
	if n := len(archivedRows(t, mem)); n != 0 {
		t.Errorf("ccarchive gained %d rows on a move, want 0", n)
	}
	if n := len(bankRows(t, mem, IsolatedArchiveBank)); n != 0 {
		t.Errorf("cci-archive gained %d rows on a move, want 0", n)
	}
}

// TestSyncIsolatedArchive: deleting a memory file of an isolated project
// archives its row to the isolated archive, never to ccarchive.
func TestSyncIsolatedArchive(t *testing.T) {
	projects, mem := applySetup(t)
	slug := claudecode.Slug(syntheticIsolated)
	writeKindsProject(t, projects, slug)
	isolateSynthetic(t)
	runSync(t, mem, syncOpts(projects, mem))
	id := DocID(slug, "feedback-note.md")
	live, ok := bankRows(t, mem, IsolatedBank(slug))[id]
	if !ok {
		t.Fatal("setup: the feedback note has no isolated row")
	}

	if err := os.Remove(memFile(projects, slug, "feedback-note.md")); err != nil {
		t.Fatal(err)
	}
	res := runSync(t, mem, syncOpts(projects, mem))

	if res.Deleted != 1 || res.DeletesWithheld {
		t.Fatalf("counts = %+v, want deleted 1 and not withheld", res)
	}
	archived, ok := bankRows(t, mem, IsolatedArchiveBank)[id]
	if !ok {
		t.Fatalf("cci-archive has no copy of %s", id)
	}
	if archived.Content != live.Content {
		t.Errorf("archived content = %q, want %q", archived.Content, live.Content)
	}
	if _, ok := archived.Metadata["deleted_at"].(string); !ok {
		t.Errorf("archived row has no deleted_at: %v", archived.Metadata)
	}
	if _, ok := archivedRows(t, mem)[id]; ok {
		t.Error("ccarchive holds a row of the isolated project")
	}
}

// TestSyncIsolatedMigratesFromCcarchive: a row of an isolated project already
// in ccarchive moves to the isolated archive and keeps its deleted_at.
func TestSyncIsolatedMigratesFromCcarchive(t *testing.T) {
	projects, mem := applySetup(t)
	slug := claudecode.Slug(syntheticIsolated)
	writeKindsProject(t, projects, slug)
	runSync(t, mem, syncOpts(projects, mem))
	if err := os.Remove(memFile(projects, slug, "feedback-note.md")); err != nil {
		t.Fatal(err)
	}
	runSync(t, mem, syncOpts(projects, mem))
	id := DocID(slug, "feedback-note.md")
	before, ok := archivedRows(t, mem)[id]
	if !ok {
		t.Fatal("setup: the removed note was not archived to ccarchive before isolation")
	}

	isolateSynthetic(t)
	runSync(t, mem, syncOpts(projects, mem))

	if _, ok := archivedRows(t, mem)[id]; ok {
		t.Error("ccarchive still holds the isolated project's archived row")
	}
	got, ok := bankRows(t, mem, IsolatedArchiveBank)[id]
	if !ok {
		t.Fatalf("cci-archive has no copy of %s after the migration", id)
	}
	if got.Content != before.Content {
		t.Errorf("migrated content = %q, want %q", got.Content, before.Content)
	}
	if got.Metadata["deleted_at"] != before.Metadata["deleted_at"] {
		t.Errorf("migrated deleted_at = %v, want the original %v", got.Metadata["deleted_at"], before.Metadata["deleted_at"])
	}
}

// TestSyncSticky: once a project's rows are in its isolated bank, removing the
// marker line keeps them there. Nothing reaches cc-global.
func TestSyncSticky(t *testing.T) {
	projects, mem := applySetup(t)
	slug := claudecode.Slug(syntheticIsolated)
	writeKindsProject(t, projects, slug)
	isolateSynthetic(t)
	runSync(t, mem, syncOpts(projects, mem))
	if n := len(bankRows(t, mem, IsolatedBank(slug))); n != 4 {
		t.Fatalf("setup: isolated bank rows = %d, want 4", n)
	}

	setExcludeFile(t, "# marker removed\n")
	res := runSync(t, mem, syncOpts(projects, mem))

	if res.Upserted != 0 || res.Deleted != 0 {
		t.Errorf("sync without the marker: upserted %d deleted %d, want 0 and 0", res.Upserted, res.Deleted)
	}
	if n := len(bankRows(t, mem, IsolatedBank(slug))); n != 4 {
		t.Errorf("isolated bank rows without the marker = %d, want 4", n)
	}
	if n := bankRowsOf(t, mem, GlobalBank, slug); n != 0 {
		t.Errorf("cc-global rows without the marker = %d, want 0", n)
	}
	if n := bankRowsOf(t, mem, ProjectBank(slug), slug); n != 0 {
		t.Errorf("cc-p- rows without the marker = %d, want 0", n)
	}
}

// TestSyncIsolatedToExcludedPurges: an isolated project that becomes excluded
// loses every row in its isolated bank, both archives and the index.
func TestSyncIsolatedToExcludedPurges(t *testing.T) {
	projects, mem := applySetup(t)
	slug := claudecode.Slug(syntheticIsolated)
	writeKindsProject(t, projects, slug)
	isolateSynthetic(t)
	runSync(t, mem, syncOpts(projects, mem))
	feedbackID := DocID(slug, "feedback-note.md")
	if err := os.Remove(memFile(projects, slug, "feedback-note.md")); err != nil {
		t.Fatal(err)
	}
	runSync(t, mem, syncOpts(projects, mem))
	// A legacy row of the project, written to ccarchive before isolation existed.
	legacy := memory.Entry{
		ID:       "legacy-row",
		Content:  "synthetic legacy body",
		Metadata: map[string]any{"document_id": DocID(slug, "legacy-note.md"), "project": slug},
	}
	if err := mem.RetainRaw(context.Background(), ArchiveBank, []memory.Entry{legacy}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{DocID(slug, "user-note.md"), DocID(slug, "project-note.md"), DocID(slug, "reference-note.md")} {
		seedVector(t, mem, id)
	}
	seedVector(t, mem, bankRows(t, mem, IsolatedArchiveBank)[feedbackID].ID)
	seedVector(t, mem, legacy.ID)
	if len(bankRows(t, mem, IsolatedBank(slug))) == 0 || len(bankRows(t, mem, IsolatedArchiveBank)) == 0 || len(archivedRows(t, mem)) == 0 {
		t.Fatal("setup: the isolated bank, cci-archive and ccarchive must each hold a row")
	}

	setExcludeFile(t, syntheticIsolated+"\n")
	runSync(t, mem, syncOpts(projects, mem))

	if n := len(bankRows(t, mem, IsolatedBank(slug))); n != 0 {
		t.Errorf("isolated bank rows after exclusion = %d, want 0", n)
	}
	if n := len(bankRows(t, mem, IsolatedArchiveBank)); n != 0 {
		t.Errorf("cci-archive rows after exclusion = %d, want 0", n)
	}
	if n := len(archivedRows(t, mem)); n != 0 {
		t.Errorf("ccarchive rows after exclusion = %d, want 0", n)
	}
	if n := reservedIndexCount(t, mem, "memory_fts"); n != 0 {
		t.Errorf("index FTS rows under cci- after exclusion = %d, want 0", n)
	}
	if n := reservedIndexCount(t, mem, "memory_vectors"); n != 0 {
		t.Errorf("index vector rows under cci- after exclusion = %d, want 0", n)
	}
}

// TestSyncDryRunIsolatedCounts: a dry run reports the isolated routing and
// writes nothing under the central root.
func TestSyncDryRunIsolatedCounts(t *testing.T) {
	projects, mem := applySetup(t)
	slug := claudecode.Slug(syntheticIsolated)
	writeKindsProject(t, projects, slug)
	isolateSynthetic(t)
	before := snapshotDir(t, mem.Root())

	dry := syncOpts(projects, mem)
	dry.DryRun = true
	res := runSync(t, mem, dry)

	if after := snapshotDir(t, mem.Root()); !reflect.DeepEqual(before, after) {
		t.Error("dry run changed files under the central root")
	}
	if res.Isolated != 4 {
		t.Errorf("Isolated = %d, want 4", res.Isolated)
	}
	found := false
	for _, b := range res.Banks {
		if b.Bank == IsolatedBank(slug) {
			found = true
			if !b.Isolated || b.Rows != 4 {
				t.Errorf("isolated bank summary = %+v, want isolated true and 4 rows", b)
			}
		}
	}
	if !found {
		t.Errorf("Banks = %+v, want the isolated bank listed", res.Banks)
	}
}

// TestRebuildKeepsIsolation: a full or scoped rebuild re-imports an isolated
// project into its isolated bank.
func TestRebuildKeepsIsolation(t *testing.T) {
	projects, mem := applySetup(t)
	slug := claudecode.Slug(syntheticIsolated)
	writeKindsProject(t, projects, slug)
	isolateSynthetic(t)
	runSync(t, mem, syncOpts(projects, mem))

	for _, scope := range []string{"", slug} {
		rebuild := syncOpts(projects, mem)
		rebuild.Rebuild = true
		rebuild.OnlySlug = scope
		runSync(t, mem, rebuild)

		if n := len(bankRows(t, mem, IsolatedBank(slug))); n != 4 {
			t.Errorf("rebuild (scope %q): isolated bank rows = %d, want 4", scope, n)
		}
		if n := bankRowsOf(t, mem, GlobalBank, slug); n != 0 {
			t.Errorf("rebuild (scope %q): cc-global rows = %d, want 0", scope, n)
		}
		if n := bankRowsOf(t, mem, ProjectBank(slug), slug); n != 0 {
			t.Errorf("rebuild (scope %q): cc-p- rows = %d, want 0", scope, n)
		}
	}
}

// TestCompactCentralNeverEmptyPrefix: the post-apply compaction collapses the
// duplicate rows of the isolated banks and leaves both archive banks byte for
// byte the same. An empty prefix would match every bank and break that.
func TestCompactCentralNeverEmptyPrefix(t *testing.T) {
	projects, mem := applySetup(t)
	slug := claudecode.Slug(syntheticIsolated)
	writeKindsProject(t, projects, slug)
	isolateSynthetic(t)
	runSync(t, mem, syncOpts(projects, mem))

	ctx := context.Background()
	for _, bank := range []string{IsolatedBank(slug), IsolatedArchiveBank, ArchiveBank} {
		for range 2 {
			dup := memory.Entry{
				Content:  "synthetic duplicate body",
				Metadata: map[string]any{"document_id": "ccm-duplicate"},
			}
			if err := mem.RetainRaw(ctx, bank, []memory.Entry{dup}); err != nil {
				t.Fatal(err)
			}
		}
	}
	banksDir := filepath.Join(mem.Root(), "banks")
	beforeFiles := snapshotDir(t, banksDir)
	isoBefore := rowTotal(t, mem, IsolatedBank(slug))

	if err := compactCentral(ctx, mem); err != nil {
		t.Fatalf("compactCentral: %v", err)
	}

	afterFiles := snapshotDir(t, banksDir)
	for _, name := range []string{ArchiveBank + ".jsonl", IsolatedArchiveBank + ".jsonl"} {
		b, okB := beforeFiles[name]
		a, okA := afterFiles[name]
		if !okB || !okA || !bytes.Equal(b.data, a.data) {
			t.Errorf("%s changed under compaction, want byte-identical", name)
		}
	}
	if isoAfter := rowTotal(t, mem, IsolatedBank(slug)); isoAfter != isoBefore-1 {
		t.Errorf("isolated bank rows = %d after compaction, want %d (the two duplicates collapse to one)", isoAfter, isoBefore-1)
	}
}

// kindOldBanks maps each memory file of writeKindsProject to the shared bank its
// row is in before the project is isolated.
func kindOldBanks(slug string) map[string]string {
	return map[string]string{
		"user-note.md":      GlobalBank,
		"feedback-note.md":  GlobalBank,
		"project-note.md":   ProjectBank(slug),
		"reference-note.md": ProjectBank(slug),
	}
}

// syncInterruptedAfterWrites runs one sync whose context is cancelled between the
// writes and the deletes of its apply, and returns the sync error.
func syncInterruptedAfterWrites(t *testing.T, mem *memory.Memory, opts SyncOptions) error {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	betweenApplyPasses = cancel
	defer func() { betweenApplyPasses = nil }()
	_, err := Sync(ctx, mem, opts)
	return err
}

// TestApplyWritesBeforeDeletes: a project moving from the shared banks to its
// isolated bank is interrupted after every write and before every delete. Each
// moved row must then be in its isolated bank and still in its shared bank, and
// nothing reaches an archive. A second, uninterrupted sync leaves each row only in
// the isolated bank.
func TestApplyWritesBeforeDeletes(t *testing.T) {
	projects, mem := applySetup(t)
	slug := claudecode.Slug(syntheticIsolated)
	writeKindsProject(t, projects, slug)
	runSync(t, mem, syncOpts(projects, mem))
	isolateSynthetic(t)

	if err := syncInterruptedAfterWrites(t, mem, syncOpts(projects, mem)); !errors.Is(err, context.Canceled) {
		t.Fatalf("interrupted sync error = %v, want context.Canceled", err)
	}
	isolated := bankRows(t, mem, IsolatedBank(slug))
	for file, old := range kindOldBanks(slug) {
		id := DocID(slug, file)
		if _, ok := isolated[id]; !ok {
			t.Errorf("%s: no row in the isolated bank after the interruption", file)
		}
		if _, ok := bankRows(t, mem, old)[id]; !ok {
			t.Errorf("%s: row missing from its shared bank %s after the interruption, so it is in no bank", file, old)
		}
	}
	if n := rowTotal(t, mem, ArchiveBank) + rowTotal(t, mem, IsolatedArchiveBank); n != 0 {
		t.Errorf("archive rows after an interrupted move = %d, want 0 (a move archives nothing)", n)
	}

	runSync(t, mem, syncOpts(projects, mem))
	if n := len(bankRows(t, mem, IsolatedBank(slug))); n != 4 {
		t.Errorf("isolated bank rows after the second sync = %d, want 4", n)
	}
	for file, old := range kindOldBanks(slug) {
		if _, ok := bankRows(t, mem, old)[DocID(slug, file)]; ok {
			t.Errorf("%s: duplicate still in %s after the second sync", file, old)
		}
	}
}

// TestMovedRowSurvivesSourceDeleteAfterInterruption: after an interrupted move, a
// deleted source file archives its moved row to the isolated archive. The row is
// not lost.
func TestMovedRowSurvivesSourceDeleteAfterInterruption(t *testing.T) {
	projects, mem := applySetup(t)
	slug := claudecode.Slug(syntheticIsolated)
	writeKindsProject(t, projects, slug)
	runSync(t, mem, syncOpts(projects, mem))
	isolateSynthetic(t)
	// The project's rows sit in the global bank (user, feedback) or its project bank (project, reference).
	ids := []string{DocID(slug, "user-note.md"), DocID(slug, "feedback-note.md"), DocID(slug, "project-note.md"), DocID(slug, "reference-note.md")}
	sharedIDs := func() map[string]bool {
		out := map[string]bool{}
		for _, bank := range []string{GlobalBank, ProjectBank(slug)} {
			for id := range bankRows(t, mem, bank) {
				out[id] = true
			}
		}
		return out
	}
	before := sharedIDs()
	for _, id := range ids {
		if !before[id] {
			t.Fatalf("row %s is not in a shared bank before the sync", id)
		}
	}
	if err := syncInterruptedAfterWrites(t, mem, syncOpts(projects, mem)); !errors.Is(err, context.Canceled) {
		t.Fatalf("interrupted sync error = %v, want context.Canceled", err)
	}
	moved := bankRows(t, mem, IsolatedBank(slug))
	stillShared := sharedIDs()
	for _, id := range ids {
		if _, ok := moved[id]; !ok {
			t.Errorf("moved row %s is missing from its isolated bank after the interruption", id)
		}
		if !stillShared[id] {
			t.Errorf("old copy of moved row %s left its shared bank before the second sync", id)
		}
	}

	if err := os.Remove(memFile(projects, slug, "feedback-note.md")); err != nil {
		t.Fatal(err)
	}
	runSync(t, mem, syncOpts(projects, mem))

	id := DocID(slug, "feedback-note.md")
	if _, ok := bankRows(t, mem, IsolatedArchiveBank)[id]; !ok {
		t.Errorf("cci-archive has no copy of the moved row %s after its source was deleted", id)
	}
	if _, ok := archivedRows(t, mem)[id]; ok {
		t.Error("ccarchive holds the moved row of an isolated project")
	}
}
