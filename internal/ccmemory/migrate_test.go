package ccmemory

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/memory"
	"github.com/FreePeak/LeanKG/internal/sessionlink/claudecode"
)

// wantFixtureProjects is the inventory of buildFixture: alpha holds two global
// memories; beta holds three documents and two skipped files; gamma holds one
// document and one skipped file.
func wantFixtureProjects() []ProjectInventory {
	return []ProjectInventory{
		{Slug: "-work-alpha", Bank: ProjectBank("-work-alpha"), Files: 2, Global: 2},
		{Slug: "-work-beta", Bank: ProjectBank("-work-beta"), Files: 3, Skipped: 2},
		{Slug: "-work-gamma", Bank: ProjectBank("-work-gamma"), Files: 1, Skipped: 1},
	}
}

func migrateOpts(projects string, mem *memory.Memory) SyncOptions {
	return SyncOptions{Projects: projects, CentralRoot: mem.Root()}
}

func runMigrate(t *testing.T, mem *memory.Memory, opts SyncOptions) MigrateResult {
	t.Helper()
	res, err := Migrate(context.Background(), mem, opts)
	if err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	return res
}

func TestMigrateDryRunPrintsInventoryAndWritesNothing(t *testing.T) {
	projects, mem := applySetup(t)
	before := snapshotDir(t, mem.Root())
	opts := migrateOpts(projects, mem)
	opts.DryRun = true

	res := runMigrate(t, mem, opts)

	if !reflect.DeepEqual(res.Projects, wantFixtureProjects()) {
		t.Errorf("inventory = %+v, want %+v", res.Projects, wantFixtureProjects())
	}
	if res.Documents != 6 || res.Skipped != 3 || res.Upserted != 6 || res.Deleted != 0 {
		t.Errorf("plan = docs %d skipped %d upserted %d deleted %d, want 6 3 6 0",
			res.Documents, res.Skipped, res.Upserted, res.Deleted)
	}
	if res.Verified {
		t.Error("dry run reported verified; nothing was applied")
	}
	if after := snapshotDir(t, mem.Root()); !reflect.DeepEqual(before, after) {
		t.Fatalf("dry run changed the central root: %d files before, %d after", len(before), len(after))
	}
}

func TestMigrateRealRunRowsEqualFilesPerBank(t *testing.T) {
	projects, mem := applySetup(t)

	res := runMigrate(t, mem, migrateOpts(projects, mem))

	if !res.Verified || len(res.Mismatches) != 0 || res.Upserted != 6 {
		t.Fatalf("result = verified %v, mismatches %v, upserted %d; want verified, none, 6",
			res.Verified, res.Mismatches, res.Upserted)
	}
	want := map[string]int{
		GlobalBank:                 2,
		ProjectBank("-work-alpha"): 0,
		ProjectBank("-work-beta"):  3,
		ProjectBank("-work-gamma"): 1,
	}
	for bank, n := range want {
		if got := len(bankRows(t, mem, bank)); got != n {
			t.Errorf("bank %s rows = %d, want %d", bank, got, n)
		}
	}
}

// snapshotDurable is snapshotDir without the SQLite write-ahead log and shared
// memory files. The checkpoint that compaction runs rewrites those, but they
// hold no state of their own: index.db and the bank files carry it.
func snapshotDurable(t *testing.T, dir string) map[string]fileState {
	t.Helper()
	out := snapshotDir(t, dir)
	for name := range out {
		if strings.HasSuffix(name, "-wal") || strings.HasSuffix(name, "-shm") {
			delete(out, name)
		}
	}
	return out
}

func TestMigrateSecondRunChangesNothing(t *testing.T) {
	projects, mem := applySetup(t)
	runMigrate(t, mem, migrateOpts(projects, mem))
	before := snapshotDurable(t, mem.Root())

	res := runMigrate(t, mem, migrateOpts(projects, mem))

	if res.Upserted != 0 || res.Deleted != 0 || !res.Verified {
		t.Errorf("second run = upserted %d deleted %d verified %v, want 0 0 true", res.Upserted, res.Deleted, res.Verified)
	}
	if after := snapshotDurable(t, mem.Root()); !reflect.DeepEqual(before, after) {
		t.Fatalf("second run changed the central root")
	}
}

func TestMigrateLeavesSourceTreeUnchanged(t *testing.T) {
	projects, mem := applySetup(t)
	before := snapshotDir(t, projects)

	runMigrate(t, mem, migrateOpts(projects, mem))

	if after := snapshotDir(t, projects); !reflect.DeepEqual(before, after) {
		t.Fatal("migrate changed the Claude Code projects tree")
	}
}

func TestMigrateDenyListMasksCentralRoot(t *testing.T) {
	projects, mem := applySetup(t)
	writeFile(t, filepath.Join(mem.Root(), scrubFile), "Fr[e]eze\n")
	writeFile(t, memFile(projects, "-work-beta", "deploy-window.md"),
		"---\nname: Deploy window\ndescription: Freeze on Fridays.\nmetadata:\n  type: project\n---\nFreeze all deploys.\n")

	res := runMigrate(t, mem, migrateOpts(projects, mem))

	if !res.Verified {
		t.Fatalf("verified = false with mismatches %v", res.Mismatches)
	}
	for path, state := range snapshotDir(t, mem.Root()) {
		if bytes.Contains(state.data, []byte("Freeze")) {
			t.Errorf("deny-listed word found in %s", path)
		}
	}
}

func TestMigrateOnlySlugScopesInventoryAndDeletesNothingElse(t *testing.T) {
	projects, mem := applySetup(t)
	ctx := context.Background()
	runMigrate(t, mem, migrateOpts(projects, mem))

	// A slug whose source files are gone, with rows in its project bank and in
	// the global bank.
	plant := func(bank string, d Doc) {
		t.Helper()
		if _, err := mem.RetainReplacing(ctx, bank, []memory.Entry{rowFor(d, "ghost-hash")}, nil); err != nil {
			t.Fatal(err)
		}
	}
	plant(ProjectBank("-work-ghost"), Doc{Slug: "-work-ghost", File: "old.md", Name: "old", Description: "gone", Kind: KindProject, Body: "gone"})
	plant(GlobalBank, Doc{Slug: "-work-ghost", File: "rule.md", Name: "rule", Description: "gone", Kind: KindFeedback, Body: "gone"})
	// Inside the scope: beta's reference memory is gone, so its row is stale.
	if err := os.Remove(memFile(projects, "-work-beta", "api-ref.md")); err != nil {
		t.Fatal(err)
	}
	// Outside the scope: gamma's only memory is gone too.
	if err := os.Remove(memFile(projects, "-work-gamma", "ci-quirk.md")); err != nil {
		t.Fatal(err)
	}

	opts := migrateOpts(projects, mem)
	opts.OnlySlug = "-work-beta"
	res := runMigrate(t, mem, opts)

	if !res.Verified || res.Deleted != 1 || res.Documents != 2 || res.Skipped != 2 {
		t.Fatalf("beta-scoped run = verified %v deleted %d documents %d skipped %d; want true 1 2 2",
			res.Verified, res.Deleted, res.Documents, res.Skipped)
	}
	// beta's api-ref memory is gone, so its inventory is two files, two skipped.
	if want := []ProjectInventory{{Slug: "-work-beta", Bank: ProjectBank("-work-beta"), Files: 2, Skipped: 2}}; !reflect.DeepEqual(res.Projects, want) {
		t.Errorf("scoped inventory = %+v, want %+v", res.Projects, want)
	}
	if _, ok := bankRows(t, mem, ProjectBank("-work-beta"))[DocID("-work-beta", "api-ref.md")]; ok {
		t.Error("beta's stale row survived a beta-scoped run")
	}
	untouched := map[string]string{
		GlobalBank:                 DocID("-work-alpha", "prefer-tabs.md"),
		ProjectBank("-work-gamma"): DocID("-work-gamma", "ci-quirk.md"),
		ProjectBank("-work-ghost"): DocID("-work-ghost", "old.md"),
	}
	for bank, id := range untouched {
		if _, ok := bankRows(t, mem, bank)[id]; !ok {
			t.Errorf("row %s in %s was deleted by a beta-scoped run", id, bank)
		}
	}
	if _, ok := bankRows(t, mem, GlobalBank)[DocID("-work-ghost", "rule.md")]; !ok {
		t.Error("ghost's global row was deleted by a beta-scoped run")
	}
}

func TestMigrateUnknownSlugIsAnErrorAndWritesNothing(t *testing.T) {
	projects, mem := applySetup(t)
	before := snapshotDir(t, mem.Root())
	opts := migrateOpts(projects, mem)
	opts.OnlySlug = "-work-typo"

	_, err := Migrate(context.Background(), mem, opts)

	if err == nil || !strings.Contains(err.Error(), "no memory found for project -work-typo") {
		t.Fatalf("Migrate(unknown slug) error = %v, want no memory found for project -work-typo", err)
	}
	if after := snapshotDir(t, mem.Root()); !reflect.DeepEqual(before, after) {
		t.Fatal("unknown-slug migrate changed the central root")
	}
}

func TestMigrateVerifyRowsReportsMissingExtraAndHashMismatch(t *testing.T) {
	a := Key{Bank: "cc-global", DocID: "doc-a"}
	b := Key{Bank: "cc-p-x", DocID: "doc-b"}
	c := Key{Bank: "cc-p-x", DocID: "doc-c"}
	d := Key{Bank: "cc-p-y", DocID: "doc-d"}
	cases := []struct {
		name            string
		desired, actual map[Key]string
		want            []Mismatch
	}{
		{"equal sets verify", map[Key]string{a: "h1", b: "h2"}, map[Key]string{a: "h1", b: "h2"}, []Mismatch{}},
		{"empty sets verify", map[Key]string{}, map[Key]string{}, []Mismatch{}},
		{"missing row", map[Key]string{a: "h1", b: "h2"}, map[Key]string{a: "h1"},
			[]Mismatch{{Bank: b.Bank, DocID: b.DocID, Reason: "missing"}}},
		{"extra row", map[Key]string{a: "h1"}, map[Key]string{a: "h1", d: "h4"},
			[]Mismatch{{Bank: d.Bank, DocID: d.DocID, Reason: "extra"}}},
		{"hash differs", map[Key]string{b: "h2"}, map[Key]string{b: "old"},
			[]Mismatch{{Bank: b.Bank, DocID: b.DocID, Reason: "hash"}}},
		{"all kinds, sorted by bank then document",
			map[Key]string{a: "h1", b: "h2", c: "h3"}, map[Key]string{a: "x", b: "h2", d: "h4"},
			[]Mismatch{
				{Bank: a.Bank, DocID: a.DocID, Reason: "hash"},
				{Bank: c.Bank, DocID: c.DocID, Reason: "missing"},
				{Bank: d.Bank, DocID: d.DocID, Reason: "extra"},
			}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := VerifyRows(tc.desired, tc.actual); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("VerifyRows = %#v, want %#v", got, tc.want)
			}
		})
	}
}

// TestMigrateDeniedSlugWithoutMemoryDirIsNotMistyped: a project whose slug holds
// a deny-listed term keeps its rows, masked, after its memory directory is gone.
// The scope check must compare the masked slug, so the run proceeds and withholds
// its deletes instead of reporting the slug as mistyped.
func TestMigrateDeniedSlugWithoutMemoryDirIsNotMistyped(t *testing.T) {
	projects, mem := applySetup(t)
	const term = "SERVICE_DNS_PLACEHOLDER"
	slug := "-work-" + term
	writeFile(t, filepath.Join(mem.Root(), scrubFile), "SERVICE_DNS_PLACE[H]OLDER\n")
	writeFile(t, memFile(projects, slug, "a.md"), "---\nname: a\ndescription: b\n---\nBody.\n")
	runSync(t, mem, syncOpts(projects, mem))
	before := ccRowCount(t, mem)
	if err := os.RemoveAll(filepath.Join(projects, slug)); err != nil {
		t.Fatal(err)
	}
	// A fresh CLI process has no deny-list installed when migrate starts; the
	// sync above left one behind in this process, so reset it.
	_, digest, err := memory.LoadScrubFile(filepath.Join(t.TempDir(), "absent.txt"))
	if err != nil {
		t.Fatal(err)
	}
	memory.SetScrubPatterns(nil, digest)

	opts := migrateOpts(projects, mem)
	opts.OnlySlug = slug
	res, err := Migrate(context.Background(), mem, opts)
	if err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	if !res.DeletesWithheld || res.Deleted != 0 {
		t.Errorf("migrate = withheld %v deleted %d, want withheld true and 0 deleted", res.DeletesWithheld, res.Deleted)
	}
	if after := ccRowCount(t, mem); after != before {
		t.Errorf("rows = %d, want %d kept", after, before)
	}
}

// projectItem returns the inventory entry of slug, or false when it is absent.
func projectItem(ps []ProjectInventory, slug string) (ProjectInventory, bool) {
	for _, p := range ps {
		if p.Slug == slug {
			return p, true
		}
	}
	return ProjectInventory{}, false
}

// Synthetic project paths for the isolation inventory tests. Their slugs come
// from claudecode.Slug, as Claude Code derives them.
const (
	isolationAlphaPath = "/synthetic/alpha"
	isolationBetaPath  = "/synthetic/beta"
	isolationGammaPath = "/synthetic/gamma"
)

// isolationInventoryFixture is applySetup without the shared fixture: the same
// isolated environment, with synthetic alpha, beta and gamma projects written
// under a temp projects root. Alpha holds two global memories, beta three
// documents and two skipped files, gamma one document.
func isolationInventoryFixture(t *testing.T) (projects string, mem *memory.Memory) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	absent := filepath.Join(t.TempDir(), "no-scrub.txt")
	resetProcessState := func() {
		memory.SetRecorder(nil)
		_, digest, err := memory.LoadScrubFile(absent)
		if err != nil {
			t.Fatalf("LoadScrubFile: %v", err)
		}
		memory.SetScrubPatterns(nil, digest)
	}
	resetProcessState()
	t.Cleanup(resetProcessState)

	mem, err := memory.Open(context.Background(), t.TempDir(), false)
	if err != nil {
		t.Fatalf("memory.Open: %v", err)
	}
	t.Cleanup(func() { _ = mem.Close() })

	projects = t.TempDir()
	alpha, beta, gamma := claudecode.Slug(isolationAlphaPath), claudecode.Slug(isolationBetaPath), claudecode.Slug(isolationGammaPath)
	files := map[string]string{
		memFile(projects, alpha, "prefer-tabs.md"):  "---\nname: Prefer tabs\ndescription: Use tabs for indentation.\nmetadata:\n  type: feedback\n---\nUse tabs.\n",
		memFile(projects, alpha, "user-role.md"):    "---\ntype: user\n---\nFirst line here.\nSecond line.\n",
		memFile(projects, beta, "api-ref.md"):       "---\nmetadata:\n  type: reference\n---\n\nReference notes for the API.\n",
		memFile(projects, beta, "deploy-window.md"): "---\nname: Deploy window\ndescription: Freeze on Fridays.\nmetadata:\n  type: project\n---\nFreeze all deploys on Fridays.\n",
		memFile(projects, beta, "notes-plain.md"):   "Plain note first line.\n\nMore text.\n",
		memFile(projects, beta, "oversize.md"):      "---\ntype: project\n---\n" + strings.Repeat("x", 65*1024),
		memFile(projects, beta, "bad-utf8.md"):      "---\ntype: project\n---\n\xff\xfe\n",
		memFile(projects, gamma, "ci-quirk.md"):     "---\ntype: project\n---\nRestore the cache after the nightly reset.\n",
	}
	for path, content := range files {
		writeFile(t, path, content)
	}
	return projects, mem
}

// TestInventoryIsolated: beta is isolated, so its rows sit in its cci-p- bank and
// it has no global rows; gamma is excluded and stays out of the inventory.
func TestInventoryIsolated(t *testing.T) {
	projects, mem := isolationInventoryFixture(t)
	alpha, beta := claudecode.Slug(isolationAlphaPath), claudecode.Slug(isolationBetaPath)
	setExcludeFile(t, "isolate "+isolationBetaPath+"\n"+isolationGammaPath+"\n")

	res := runMigrate(t, mem, migrateOpts(projects, mem))

	want := []ProjectInventory{
		{Slug: alpha, Bank: ProjectBank(alpha), Files: 2, Global: 2},
		{Slug: beta, Bank: IsolatedBank(beta), Files: 3, Skipped: 2, Isolated: true},
	}
	if !reflect.DeepEqual(res.Projects, want) {
		t.Errorf("inventory = %+v, want %+v", res.Projects, want)
	}
	if !res.Verified {
		t.Errorf("verified = false with mismatches %v", res.Mismatches)
	}
	if n := len(bankRows(t, mem, IsolatedBank(beta))); n != 3 {
		t.Errorf("isolated bank rows = %d, want 3", n)
	}
	if n := len(bankRows(t, mem, ProjectBank(beta))); n != 0 {
		t.Errorf("normal bank of isolated project has %d rows, want 0", n)
	}
	if n := bankRowsOf(t, mem, GlobalBank, beta); n != 0 {
		t.Errorf("global bank has %d rows of isolated project, want 0", n)
	}
}

// TestInventoryDryRunNoWrites: a dry run under a changed list reports the new
// destination of beta and writes nothing.
func TestInventoryDryRunNoWrites(t *testing.T) {
	projects, mem := isolationInventoryFixture(t)
	beta := claudecode.Slug(isolationBetaPath)
	runMigrate(t, mem, migrateOpts(projects, mem))
	setExcludeFile(t, "isolate "+isolationBetaPath+"\n")
	before := snapshotDir(t, mem.Root())
	opts := migrateOpts(projects, mem)
	opts.DryRun = true

	res := runMigrate(t, mem, opts)

	item, ok := projectItem(res.Projects, beta)
	if !ok || !item.Isolated || item.Bank != IsolatedBank(beta) {
		t.Errorf("dry-run beta = %+v (found %v), want isolated in %s", item, ok, IsolatedBank(beta))
	}
	if after := snapshotDir(t, mem.Root()); !reflect.DeepEqual(before, after) {
		t.Fatalf("dry run changed the central root: %d files before, %d after", len(before), len(after))
	}
}

// TestVerifyIsolationMismatch: a row whose bank kind does not match its project's
// routing is reported as isolation; a correct layout reports nothing.
func TestVerifyIsolationMismatch(t *testing.T) {
	betaIso := Key{Bank: IsolatedBank("-synthetic-beta"), DocID: DocID("-synthetic-beta", "api.md")}
	betaLeftGlobal := Key{Bank: GlobalBank, DocID: DocID("-synthetic-beta", "rule.md")}
	betaLeftNormal := Key{Bank: ProjectBank("-synthetic-beta"), DocID: DocID("-synthetic-beta", "ref.md")}
	alphaIso := Key{Bank: IsolatedBank("-synthetic-alpha"), DocID: DocID("-synthetic-alpha", "tabs.md")}
	alphaNormal := Key{Bank: ProjectBank("-synthetic-alpha"), DocID: DocID("-synthetic-alpha", "tabs.md")}
	isolated := func(slug string) bool { return slug == "-synthetic-beta" }
	cases := []struct {
		name            string
		desired, actual map[Key]string
		rowSlug         map[Key]string
		want            []Mismatch
	}{
		{"isolated row left in cc-global", map[Key]string{betaIso: "h"}, map[Key]string{betaIso: "h", betaLeftGlobal: "h"},
			map[Key]string{betaIso: "-synthetic-beta", betaLeftGlobal: "-synthetic-beta"},
			[]Mismatch{{Bank: betaLeftGlobal.Bank, DocID: betaLeftGlobal.DocID, Reason: "isolation"}}},
		{"isolated row left in cc-p-", map[Key]string{betaIso: "h"}, map[Key]string{betaIso: "h", betaLeftNormal: "h"},
			map[Key]string{betaIso: "-synthetic-beta", betaLeftNormal: "-synthetic-beta"},
			[]Mismatch{{Bank: betaLeftNormal.Bank, DocID: betaLeftNormal.DocID, Reason: "isolation"}}},
		{"normal row left in isolated bank", map[Key]string{alphaNormal: "h"}, map[Key]string{alphaNormal: "h", alphaIso: "h"},
			map[Key]string{alphaNormal: "-synthetic-alpha", alphaIso: "-synthetic-alpha"},
			[]Mismatch{{Bank: alphaIso.Bank, DocID: alphaIso.DocID, Reason: "isolation"}}},
		{"correct isolated layout", map[Key]string{betaIso: "h"}, map[Key]string{betaIso: "h"},
			map[Key]string{betaIso: "-synthetic-beta"}, []Mismatch{}},
		{"correct normal layout", map[Key]string{alphaNormal: "h"}, map[Key]string{alphaNormal: "h"},
			map[Key]string{alphaNormal: "-synthetic-alpha"}, []Mismatch{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := verifyRoutes(tc.desired, tc.actual, tc.rowSlug, isolated); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("verifyRoutes = %#v, want %#v", got, tc.want)
			}
		})
	}
}

// TestVerifyUnchangedForNormalProjects: with no isolated project, verifyRoutes
// returns exactly what VerifyRows returns, including its missing, extra and hash
// reasons.
func TestVerifyUnchangedForNormalProjects(t *testing.T) {
	alpha := Key{Bank: ProjectBank("-synthetic-alpha"), DocID: DocID("-synthetic-alpha", "a.md")}
	beta := Key{Bank: ProjectBank("-synthetic-beta"), DocID: DocID("-synthetic-beta", "b.md")}
	betaExtra := Key{Bank: ProjectBank("-synthetic-beta"), DocID: DocID("-synthetic-beta", "gone.md")}
	global := Key{Bank: GlobalBank, DocID: DocID("-synthetic-alpha", "rule.md")}
	desired := map[Key]string{alpha: "h1", beta: "h2", global: "h3"}
	actual := map[Key]string{alpha: "old", betaExtra: "h4"}
	rowSlug := map[Key]string{alpha: "-synthetic-alpha", betaExtra: "-synthetic-beta"}
	none := func(string) bool { return false }

	want := VerifyRows(desired, actual)
	got := verifyRoutes(desired, actual, rowSlug, none)

	if len(want) != 4 || !reflect.DeepEqual(got, want) {
		t.Fatalf("verifyRoutes = %#v, want VerifyRows = %#v", got, want)
	}
}
