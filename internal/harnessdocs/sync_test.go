package harnessdocs

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/FreePeak/LeanKG/internal/ccmemory"
	"github.com/FreePeak/LeanKG/internal/sessionlink/claudecode"
)

func TestEditDeleteAndEmptyScan(t *testing.T) {
	f := newFixture(t)
	f.write(".claude/rules/a.md", "alpha rule\n")
	f.write(".claude/rules/b.md", "bravo rule\n")
	if res := f.sync(""); res.Upserted != 2 || res.Deleted != 0 {
		t.Fatalf("first run = %+v", res)
	}
	// Unchanged files are not read again, even by a run that changes nothing.
	old := readFile
	reads := 0
	readFile = func(p string) ([]byte, error) { reads++; return old(p) }
	t.Cleanup(func() { readFile = old })
	if res := f.sync(""); res.Upserted != 0 || res.Deleted != 0 || reads != 0 {
		t.Fatalf("second run = %+v, reads %d; want no change and no read", res, reads)
	}

	f.write(".claude/rules/a.md", "charlie rule, edited\n")
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(f.path(".claude/rules/a.md"), later, later); err != nil {
		t.Fatal(err)
	}
	f.sync("")
	if got := names(f.search("", "charlie")); !slices.Equal(got, []string{"a"}) {
		t.Errorf("after edit: %v", got)
	}
	if got := f.search("", "alpha"); len(got) != 0 {
		t.Errorf("old text still found: %v", keys(got))
	}

	if err := os.Remove(f.path(".claude/rules/b.md")); err != nil {
		t.Fatal(err)
	}
	if res := f.sync(""); res.Deleted != 1 {
		t.Errorf("after delete: %+v", res)
	}
	if got := names(f.list("")); !slices.Equal(got, []string{"a"}) {
		t.Errorf("rows = %v", got)
	}

	if err := os.RemoveAll(f.path(".claude")); err != nil {
		t.Fatal(err)
	}
	if res := f.sync(""); !res.DeletesWithheld || res.Deleted != 0 {
		t.Errorf("empty scan: %+v, want deletes withheld", res)
	}
	if got := names(f.list("")); !slices.Equal(got, []string{"a"}) {
		t.Errorf("rows after empty scan = %v", got)
	}
}

func TestFailedScanWithholdsDeletes(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("permission checks do not apply to root")
	}
	f := newFixture(t)
	f.write(".claude/rules/a.md", "alpha\n")
	f.write(".claude/agents/b.md", "bravo\n")
	f.sync("")
	if err := os.Chmod(f.path(".claude/rules"), 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(f.path(".claude/rules"), 0o755) })
	if res := f.sync(""); !res.DeletesWithheld || res.Deleted != 0 {
		t.Errorf("failed scan: %+v", res)
	}
}

func TestRefreshOnlyKeepsAnExistingIndexFresh(t *testing.T) {
	f := newFixture(t)
	f.write(".claude/rules/a.md", "alpha\n")
	refresh := func() (SyncResult, error) {
		return Sync(context.Background(), SyncOptions{Home: f.home, Refresh: true})
	}
	if _, err := refresh(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(f.path(".leankg")); !os.IsNotExist(err) {
		t.Fatalf("a refresh built the first index: %v", err)
	}
	f.sync("")
	f.write(".claude/rules/b.md", "bravo\n")
	if res, err := refresh(); err != nil || res.Upserted != 1 {
		t.Fatalf("refresh = %+v, %v", res, err)
	}
	for i := range refreshMaxUpserts + 1 {
		f.write(fmt.Sprintf(".claude/rules/many%03d.md", i), fmt.Sprintf("text %d\n", i))
	}
	if _, err := refresh(); !errors.Is(err, ErrTooManyChanges) {
		t.Fatalf("large refresh: %v", err)
	}
	if got := names(f.list("")); !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("a refused refresh wrote rows: %d", len(got))
	}
}

func TestLostManifestAndBankAreRebuilt(t *testing.T) {
	f := newFixture(t)
	f.write(".claude/rules/a.md", "alpha\n")
	f.write(".claude/rules/b.md", "bravo\n")
	f.sync("")
	if err := os.RemoveAll(f.path(".leankg/memory/harness")); err != nil {
		t.Fatal(err)
	}
	if res := f.sync(""); res.Upserted != 0 || res.Deleted != 0 {
		t.Errorf("without a manifest: %+v", res)
	}
	banks, err := filepath.Glob(f.path(".leankg/memory/banks/cci-h-global-*.jsonl"))
	if err != nil || len(banks) == 0 {
		t.Fatalf("banks = %v, %v", banks, err)
	}
	if err := os.Remove(banks[0]); err != nil {
		t.Fatal(err)
	}
	f.sync("")
	if got := names(f.list("")); !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("rows = %v", got)
	}
}

func TestDryRunAndEmptyHomeCreateNothing(t *testing.T) {
	f := newFixture(t)
	f.sync(f.project)
	if _, err := os.Stat(f.path(".leankg")); !os.IsNotExist(err) {
		t.Fatalf("an empty home created the central root: %v", err)
	}
	f.write(".claude/rules/a.md", "alpha\n")
	res, err := Sync(context.Background(), SyncOptions{Home: f.home, DryRun: true})
	if err != nil || res.Upserted != 1 {
		t.Fatalf("dry run = %+v, %v", res, err)
	}
	if _, err := os.Stat(f.path(".leankg")); !os.IsNotExist(err) {
		t.Fatalf("dry run created the central root: %v", err)
	}
}

func TestLeankgHomeHoldsTheBanks(t *testing.T) {
	f := newFixture(t)
	other := t.TempDir()
	t.Setenv("LEANKG_HOME", other)
	f.write(".claude/rules/a.md", "alpha\n")
	f.sync("")
	if _, err := os.Stat(filepath.Join(other, "memory", "index.db")); err != nil {
		t.Fatalf("no index under LEANKG_HOME: %v", err)
	}
	if _, err := os.Stat(f.path(".leankg")); !os.IsNotExist(err) {
		t.Fatalf("wrote under HOME: %v", err)
	}
}

func TestProjectRowsAreVisibleOnlyToThatProject(t *testing.T) {
	f := newFixture(t)
	f.mkdir("work/other/.git")
	f.write("work/proj/.claude/rules/mine.md", "zebra mine\n")
	f.write("work/other/.claude/rules/theirs.md", "zebra theirs\n")
	f.sync(f.project)
	f.sync(f.path("work/other"))
	if got := names(f.search(f.project, "zebra")); !slices.Equal(got, []string{"mine"}) {
		t.Errorf("proj sees %v", got)
	}
	if got := names(f.list(f.path("work/other/sub"))); !slices.Equal(got, []string{"theirs"}) {
		t.Errorf("other sees %v", got)
	}
	if got := f.search("", "zebra"); len(got) != 0 {
		t.Errorf("no project sees %v", keys(got))
	}
}

func TestExcludedAndIsolatedProjects(t *testing.T) {
	f := newFixture(t)
	f.mkdir("work/iso/.git")
	f.write("work/proj/CLAUDE.md", "yak excluded\n")
	f.write("work/iso/CLAUDE.md", "yak isolated\n")
	f.write("work/proj/shared-rule.md", "yak linked from the excluded project\n")
	f.link(f.path("work/proj/shared-rule.md"), ".claude/rules/linked.md")
	f.sync(f.project)
	if got := f.search(f.project, "yak"); len(got) != 2 {
		t.Fatalf("before exclusion: %v", keys(got))
	}
	f.write("memory-exclude", f.project+"\nisolate "+f.path("work/iso")+"\n")
	// Reads honour the list before the next sync does.
	if got := f.search(f.project, "yak"); len(got) != 0 {
		t.Errorf("excluded rows read before a sync: %v", keys(got))
	}
	if res := f.sync(f.project); !res.ProjectExcluded {
		t.Errorf("result = %+v, want ProjectExcluded", res)
	}
	if got := f.search(f.project, "yak"); len(got) != 0 {
		t.Errorf("excluded project still indexed: %v", keys(got))
	}
	f.sync(f.path("work/iso"))
	if got := names(f.search(f.path("work/iso"), "yak")); !slices.Equal(got, []string{"CLAUDE"}) {
		t.Errorf("isolated project sees its own rows: %v", got)
	}
	if got := f.search(f.project, "isolated"); len(got) != 0 {
		t.Errorf("isolated rows leaked: %v", keys(got))
	}
}

func TestMemorySyncLeavesHarnessBanksAlone(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.write(".claude/rules/a.md", "alpha rule\n")
	f.write("work/proj/CLAUDE.md", "project text\n")
	f.write("work/iso/.keep", "")
	f.write(".claude/projects/"+claudecode.Slug(f.project)+"/memory/m.md", "---\ntype: feedback\n---\nuse tabs\n")
	f.write("memory-exclude", "isolate "+f.path("work/iso")+"\n")
	f.sync(f.project)
	before := keys(f.list(f.project))

	mem := f.open()
	opts := ccmemory.SyncOptions{Projects: claudecode.ProjectsRoot(f.home), CentralRoot: mem.Root()}
	if _, err := ccmemory.Sync(ctx, mem, opts); err != nil {
		t.Fatal(err)
	}
	opts.Rebuild = true
	res, err := ccmemory.Sync(ctx, mem, opts)
	if err != nil {
		t.Fatal(err)
	}
	if res.Deleted != 1 {
		t.Errorf("rebuild deleted %d rows, want the one memory row", res.Deleted)
	}
	opts.Rebuild = false
	mig, err := ccmemory.Migrate(ctx, mem, opts)
	if err != nil || !mig.Verified {
		t.Fatalf("migrate = %+v, %v", mig, err)
	}
	restored, err := ccmemory.Restore(ctx, mem, ccmemory.RestoreOptions{Projects: opts.Projects, Into: t.TempDir(), Deleted: true})
	if err != nil {
		t.Fatal(err)
	}
	if restored.Written != 1+restored.ArchivedIncluded {
		t.Errorf("restore wrote %+v: harness rows must not be restored", restored)
	}
	if got := keys(f.list(f.project)); !slices.Equal(got, before) {
		t.Errorf("harness rows changed: %v, was %v", got, before)
	}
}
