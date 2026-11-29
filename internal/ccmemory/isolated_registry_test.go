package ccmemory

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/memory"
	"github.com/FreePeak/LeanKG/internal/sessionlink/claudecode"
)

// registryCanary is a synthetic memory body that no foreign reader may see.
const registryCanary = "CANARY-REGISTRY-SYNTHETIC"

// registryLines returns the non-blank lines of the registry file.
func registryLines(t *testing.T, mem *memory.Memory) []string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(mem.Root(), isolatedRegistryFile))
	if err != nil {
		t.Fatalf("read registry: %v", err)
	}
	var out []string
	for line := range strings.SplitSeq(string(data), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			out = append(out, line)
		}
	}
	return out
}

// registryHas reports whether the registry lists slug in its masked form.
func registryHas(t *testing.T, mem *memory.Memory, slug string) bool {
	t.Helper()
	return slices.Contains(registryLines(t, mem), memory.Redact(slug))
}

// assertNamesRegistryOnly fails unless err is set, names the registry file and
// shows neither the central root nor the projects root.
func assertNamesRegistryOnly(t *testing.T, err error, root, projects string) {
	t.Helper()
	if err == nil {
		t.Fatal("unreadable registry: error = nil, want an error")
	}
	msg := err.Error()
	if !strings.Contains(msg, isolatedRegistryFile) {
		t.Errorf("error %q does not name %s", msg, isolatedRegistryFile)
	}
	for _, p := range []string{root, projects} {
		if strings.Contains(msg, p) {
			t.Errorf("error %q shows the path %s", msg, p)
		}
	}
}

// TestRegistryAddedWhenIsolatedSyncWrites: a sync that routes a project as
// isolated lists its masked slug in the registry.
func TestRegistryAddedWhenIsolatedSyncWrites(t *testing.T) {
	projects, mem := applySetup(t)
	slug := claudecode.Slug(syntheticIsolated)
	writeKindsProject(t, projects, slug)
	isolateSynthetic(t)

	runSync(t, mem, syncOpts(projects, mem))

	if !registryHas(t, mem, slug) {
		t.Errorf("registry lines = %q, want the isolated project's slug", registryLines(t, mem))
	}
}

// TestRegistryNotWrittenOnDryRun: a dry run of an isolated project writes no
// registry, and changes nothing under the central root.
func TestRegistryNotWrittenOnDryRun(t *testing.T) {
	projects, mem := applySetup(t)
	slug := claudecode.Slug(syntheticIsolated)
	writeKindsProject(t, projects, slug)
	isolateSynthetic(t)
	before := snapshotDir(t, mem.Root())

	dry := syncOpts(projects, mem)
	dry.DryRun = true
	runSync(t, mem, dry)

	if after := snapshotDir(t, mem.Root()); !reflect.DeepEqual(before, after) {
		t.Error("dry run changed files under the central root")
	}
	if _, err := os.Stat(filepath.Join(mem.Root(), isolatedRegistryFile)); !os.IsNotExist(err) {
		t.Errorf("registry after a dry run: stat error = %v, want not exist", err)
	}
}

// TestStickyPersistsAfterBankEmpties: once the marker line is removed and the
// isolated bank has emptied, a new memory file of the project still lands in its
// isolated bank. No shared bank holds it and no foreign reader sees it.
func TestStickyPersistsAfterBankEmpties(t *testing.T) {
	projects, mem := applySetup(t)
	slug := claudecode.Slug(syntheticIsolated)
	writeKindsProject(t, projects, slug)
	isolateSynthetic(t)
	runSync(t, mem, syncOpts(projects, mem))

	setExcludeFile(t, "# marker removed\n")
	runSync(t, mem, syncOpts(projects, mem))
	for _, file := range []string{"user-note.md", "feedback-note.md", "project-note.md", "reference-note.md"} {
		if err := os.Remove(memFile(projects, slug, file)); err != nil {
			t.Fatal(err)
		}
	}
	runSync(t, mem, syncOpts(projects, mem))
	if n := len(bankRows(t, mem, IsolatedBank(slug))); n != 0 {
		t.Fatalf("setup: isolated bank rows after its files are gone = %d, want 0", n)
	}

	writeFile(t, memFile(projects, slug, "fresh-note.md"), "---\ntype: project\n---\n"+registryCanary+" body\n")
	runSync(t, mem, syncOpts(projects, mem))

	if n := len(bankRows(t, mem, IsolatedBank(slug))); n != 1 {
		t.Errorf("isolated bank rows after a new memory file = %d, want 1", n)
	}
	if n := bankRowsOf(t, mem, GlobalBank, slug); n != 0 {
		t.Errorf("cc-global rows of the sticky project = %d, want 0", n)
	}
	if n := bankRowsOf(t, mem, ProjectBank(slug), slug); n != 0 {
		t.Errorf("cc-p- rows of the sticky project = %d, want 0", n)
	}
	res := recallOK(t, mem, RecallRequest{Query: registryCanary, Scope: scopeAll, Caller: "-synthetic-foreign-project"})
	for _, m := range res.Memories {
		if strings.Contains(m.Content, registryCanary) {
			t.Errorf("foreign recall returned the sticky project's memory %q", m.Name)
		}
	}
}

// TestRegistryRemovedOnlyOnExclude: deleting the marker line keeps the registry
// entry. Only a plain exclude line removes it, and purges the project's rows.
func TestRegistryRemovedOnlyOnExclude(t *testing.T) {
	projects, mem := applySetup(t)
	slug := claudecode.Slug(syntheticIsolated)
	writeKindsProject(t, projects, slug)
	isolateSynthetic(t)
	runSync(t, mem, syncOpts(projects, mem))

	setExcludeFile(t, "# marker removed\n")
	runSync(t, mem, syncOpts(projects, mem))
	if !registryHas(t, mem, slug) {
		t.Error("marker removed: registry lost the isolated project, want the entry kept")
	}

	setExcludeFile(t, syntheticIsolated+"\n")
	runSync(t, mem, syncOpts(projects, mem))
	if registryHas(t, mem, slug) {
		t.Error("plain exclude line: registry still lists the excluded project")
	}
	if n := len(bankRows(t, mem, IsolatedBank(slug))); n != 0 {
		t.Errorf("isolated bank rows after exclusion = %d, want 0", n)
	}
}

// TestRegistryUnreadableFailsClosed: a registry that exists but cannot be read
// stops the sync and the migrate inventory, with an error that names the file
// only. Nothing is written.
func TestRegistryUnreadableFailsClosed(t *testing.T) {
	projects, mem := applySetup(t)
	slug := claudecode.Slug(syntheticIsolated)
	writeKindsProject(t, projects, slug)
	isolateSynthetic(t)
	runSync(t, mem, syncOpts(projects, mem))

	registry := filepath.Join(mem.Root(), isolatedRegistryFile)
	if err := os.RemoveAll(registry); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(registry, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, memFile(projects, slug, "new-note.md"), "---\ntype: project\n---\nsynthetic new body\n")
	before := snapshotDir(t, mem.Root())

	_, err := Sync(context.Background(), mem, syncOpts(projects, mem))
	assertNamesRegistryOnly(t, err, mem.Root(), projects)
	_, err = Migrate(context.Background(), mem, syncOpts(projects, mem))
	assertNamesRegistryOnly(t, err, mem.Root(), projects)

	if after := snapshotDir(t, mem.Root()); !reflect.DeepEqual(before, after) {
		t.Error("a run with an unreadable registry changed files under the central root")
	}
}

// TestRegistryFileModeAndLocation: the registry is a 0600 file directly under the
// central root, never inside the banks directory.
func TestRegistryFileModeAndLocation(t *testing.T) {
	projects, mem := applySetup(t)
	writeKindsProject(t, projects, claudecode.Slug(syntheticIsolated))
	isolateSynthetic(t)
	runSync(t, mem, syncOpts(projects, mem))

	fi, err := os.Stat(filepath.Join(mem.Root(), isolatedRegistryFile))
	if err != nil {
		t.Fatalf("registry directly under the root: %v", err)
	}
	if perm := fi.Mode().Perm(); perm != 0o600 {
		t.Errorf("registry mode = %v, want 0600", perm)
	}
	if _, err := os.Stat(filepath.Join(mem.Root(), "banks", isolatedRegistryFile)); !os.IsNotExist(err) {
		t.Errorf("registry under banks: stat error = %v, want not exist", err)
	}
}

// TestMigratedNotCountedAsDeleted: a row of an isolated project moved from
// ccarchive to cci-archive is reported as migrated, not as deleted.
func TestMigratedNotCountedAsDeleted(t *testing.T) {
	projects, mem := applySetup(t)
	slug := claudecode.Slug(syntheticIsolated)
	writeKindsProject(t, projects, slug)
	runSync(t, mem, syncOpts(projects, mem))
	if err := os.Remove(memFile(projects, slug, "feedback-note.md")); err != nil {
		t.Fatal(err)
	}
	runSync(t, mem, syncOpts(projects, mem))
	isolateSynthetic(t)

	res := runSync(t, mem, syncOpts(projects, mem))

	if res.Migrated != 1 {
		t.Errorf("Migrated = %d, want 1 (the archived feedback row)", res.Migrated)
	}
	if res.Deleted != 3 {
		t.Errorf("Deleted = %d, want 3 (the three moved rows; the migrated copy is not a deletion)", res.Deleted)
	}
}
