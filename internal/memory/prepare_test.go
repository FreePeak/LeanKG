package memory

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/FreePeak/LeanKG/internal/flock"
)

// staleRoot is a memory tree with one indexed line whose index.db an older
// version built, and whose bank lock another process holds.
func staleRoot(t *testing.T) (root string, release func()) {
	t.Helper()
	ctx := context.Background()
	root = filepath.Join(t.TempDir(), "memory")
	m, err := OpenRoot(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Create(ctx, "topics/a.md", "zebra one\n"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.fts.ExecContext(ctx, `UPDATE memory_meta SET value = '3' WHERE key = 'index_version'`); err != nil {
		t.Fatal(err)
	}
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	release, err = flock.TryLock(filepath.Join(root, bankLockFile))
	if err != nil {
		t.Fatal(err)
	}
	return root, release
}

func shortWaits(t *testing.T) {
	t.Helper()
	bank, prepare := bankLockWait, prepareWait
	bankLockWait, prepareWait = 100*time.Millisecond, 100*time.Millisecond
	t.Cleanup(func() { bankLockWait, prepareWait = bank, prepare })
}

// A rebuild waits for another process longer than a single write does.
func TestOpenWaitsForAnotherRebuild(t *testing.T) {
	shortWaits(t)
	root, release := staleRoot(t)
	timer := time.AfterFunc(5*bankLockWait, release)
	defer timer.Stop()
	m, err := OpenRoot(context.Background(), root)
	if err != nil {
		t.Fatalf("open during another rebuild: %v", err)
	}
	m.Close()
}

// A server opens at once, says that the index is being prepared, and serves
// once the other process is done.
func TestOpenServingDoesNotWaitForTheIndex(t *testing.T) {
	shortWaits(t)
	ctx := context.Background()
	root, release := staleRoot(t)
	m, err := OpenServingRoot(ctx, root)
	if err != nil {
		release()
		t.Fatalf("OpenServingRoot: %v", err)
	}
	defer m.Close()
	_, searchErr := m.Search(ctx, "zebra", 5)
	_, recallErr := m.Recall(ctx, "b", "zebra", 5)
	_, retainErr := m.Retain(ctx, "b", []Entry{{Content: "x"}}, 1)
	writeErr := m.Create(ctx, "topics/b.md", "x\n")
	for name, err := range map[string]error{"search": searchErr, "recall": recallErr, "retain": retainErr, "create": writeErr} {
		if !errors.Is(err, ErrIndexPreparing) {
			t.Errorf("%s while preparing = %v, want ErrIndexPreparing", name, err)
		}
	}
	release()
	<-m.prepared
	hits, err := m.Search(ctx, "zebra", 5)
	if err != nil || len(hits) != 1 {
		t.Fatalf("search after preparing = %v, %v", hits, err)
	}
}

// A rebuild that another process finished while this one waited is not repeated.
func TestPrepareSkipsAFinishedRebuild(t *testing.T) {
	shortWaits(t)
	ctx := context.Background()
	root, release := staleRoot(t)
	m, err := OpenServingRoot(ctx, root)
	if err != nil {
		release()
		t.Fatal(err)
	}
	defer m.Close()
	other, err := openFTS(ctx, filepath.Join(root, "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	for _, stmt := range []string{
		`INSERT INTO memory_fts(kind, path, bank, entry_id, doc, body) VALUES ('file', 'marker', '', '', 'marker', 'marker')`,
		`UPDATE memory_meta SET value = '` + indexVersion + `' WHERE key = 'index_version'`,
	} {
		if _, err := other.ExecContext(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	release()
	<-m.prepared
	if hits, err := m.Search(ctx, "marker", 5); err != nil || len(hits) != 1 {
		t.Fatalf("the finished rebuild was repeated: %v, %v", hits, err)
	}
}

// Close stops a preparation that is still waiting.
func TestCloseStopsPreparing(t *testing.T) {
	shortWaits(t)
	root, release := staleRoot(t)
	defer release()
	m, err := OpenServingRoot(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
}

// SQLite's extended busy codes carry no SQLITE_BUSY name, and they are just as
// much worth another try.
func TestIndexBusyCoversExtendedBusyCodes(t *testing.T) {
	for msg, want := range map[string]bool{
		"database is locked (5) (SQLITE_BUSY)": true,
		"database is locked (261)":             true, // SQLITE_BUSY_RECOVERY
		"no such table: memories (1)":          false,
	} {
		if got := indexBusy(fmt.Errorf("memory: schema: %s", msg)); got != want {
			t.Errorf("indexBusy(%q) = %v, want %v", msg, got, want)
		}
	}
}
