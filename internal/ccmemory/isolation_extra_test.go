package ccmemory

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/flock"
	"github.com/FreePeak/LeanKG/internal/memory"
	"github.com/FreePeak/LeanKG/internal/sessionlink/claudecode"
)

// recallText returns the agent_recall answer of mem for caller and scope, as the
// JSON the leak matrix compares.
func recallText(t *testing.T, mem *memory.Memory, scope, caller string) string {
	t.Helper()
	return mustJSON(t, recallOK(t, mem, RecallRequest{Query: leakProbe, Limit: maxRecallLimit, Scope: scope, Caller: caller}))
}

// leakReaderNamed returns the matrix reader with the given name.
func leakReaderNamed(name string) leakReader {
	for _, r := range leakReaders() {
		if r.name == name {
			return r
		}
	}
	panic("no leak reader " + name)
}

// assertHookSkipsStale runs the SessionStart hook for every caller of the matrix.
// It fails when a stale row of an isolated project is injected for any caller, the
// owner included, and when a normal row is missing, so the test is not vacuous. It
// then checks that both stale rows are still stored, which shows the sync did not
// run.
func assertHookSkipsStale(t *testing.T, fx *leakFixture, staleI1, staleI2 string) {
	t.Helper()
	runLeakReaders(t, fx, []leakReader{leakReaderNamed("hook SessionStart")})
	stale := []string{staleI1, staleI2}
	for _, c := range leakCallers {
		out := fx.outputs["hook SessionStart|"+c.name]
		for _, canary := range stale {
			if strings.Contains(out, canary) {
				t.Errorf("caller %s, reader hook SessionStart: stale canary %s of an isolated project was injected", c.name, canary)
			}
		}
		// Positive control: a normal row from another project is injected.
		normal := leakCanary("N1", "feedback")
		if c.owner == "N1" {
			normal = leakCanary("N2", "feedback")
		}
		requireCanaries(t, "caller "+c.name+", reader hook SessionStart", out, normal)
	}
	requireCanaries(t, "after the hook: stale row of I1 still stored, sync skipped", recallText(t, fx.mem, scopeGlobal, claudecode.Slug(leakIsoOne)), staleI1)
	requireCanaries(t, "after the hook: stale row of I2 still stored, sync skipped", recallText(t, fx.mem, scopeGlobal, claudecode.Slug(leakIsoTwo)), staleI2)
}

// TestIsolationExtraHookSyncSkipped: the SessionStart hook injects no row of an
// isolated project when its sync is skipped. The directories of I1 and I2 stay in
// place, so only the skip can keep the sync from acting on the stale rows. The sync
// is skipped two ways: another holder has the sync lock (the hook's TryLock fails),
// or the sync budget is spent. A final sync that runs removes the stale rows, which
// shows that the rows would have been removed had the sync run.
func TestIsolationExtraHookSyncSkipped(t *testing.T) {
	fx := newLeakFixture(t, leakExtra)
	staleI1 := leakCanary("I1", "stale2")
	staleI2 := leakCanary("I2", "stale2")
	seedLeakStaleRow(t, fx.mem, GlobalBank, claudecode.Slug(leakIsoOne), staleI1)
	seedLeakStaleRow(t, fx.mem, GlobalBank, claudecode.Slug(leakIsoTwo), staleI2)
	// Seed check: each owner reads its stale row under global, so the row is stored.
	requireCanaries(t, "seed: recall scope=global for I1", recallText(t, fx.mem, scopeGlobal, claudecode.Slug(leakIsoOne)), staleI1)
	requireCanaries(t, "seed: recall scope=global for I2", recallText(t, fx.mem, scopeGlobal, claudecode.Slug(leakIsoTwo)), staleI2)

	t.Run("sync lock held by another holder", func(t *testing.T) {
		release, err := flock.TryLock(filepath.Join(memory.GlobalRoot(fx.home), syncLockFile))
		if err != nil {
			t.Fatal(err)
		}
		defer release()
		assertHookSkipsStale(t, fx, staleI1, staleI2)
	})
	t.Run("sync budget spent", func(t *testing.T) {
		spendSyncBudget(t)
		assertHookSkipsStale(t, fx, staleI1, staleI2)
	})
	t.Run("control: a sync that runs removes the stale rows", func(t *testing.T) {
		runSync(t, fx.mem, syncOpts(fx.projects, fx.mem))
		requireAbsent(t, "after a sync that runs: global row of I1", recallText(t, fx.mem, scopeGlobal, claudecode.Slug(leakIsoOne)), staleI1)
		requireAbsent(t, "after a sync that runs: global row of I2", recallText(t, fx.mem, scopeGlobal, claudecode.Slug(leakIsoTwo)), staleI2)
	})
}

// requireAbsent fails when text holds canary.
func requireAbsent(t *testing.T, label, text, canary string) {
	t.Helper()
	if strings.Contains(text, canary) {
		t.Errorf("%s: canary %s is still stored", label, canary)
	}
}

// TestIsolationExtraSameSlugSharesIdentity: two paths that differ only in
// punctuation give one slug, because Claude Code turns every non-alphanumeric
// character into a dash. Claude Code therefore shares one memory directory between
// them, and LeanKG shares one isolated bank. This is documented-expected behaviour
// that mirrors Claude Code sharing the memory directory: a caller at either path
// reads I1's rows, and a normal project reads none of them.
func TestIsolationExtraSameSlugSharesIdentity(t *testing.T) {
	home := hookFixtureEnv(t)
	projects := claudecode.ProjectsRoot(home)
	mem := centralMemory(t, home)
	dotPath, dashPath := "/synthetic/a/my.proj", "/synthetic/a/my-proj"
	if claudecode.Slug(dotPath) != claudecode.Slug(dashPath) {
		t.Fatalf("setup: the two paths give different slugs %q and %q", claudecode.Slug(dotPath), claudecode.Slug(dashPath))
	}
	for _, label := range leakLabels {
		writeLeakNote(t, projects, leakProject{name: "I1", path: dotPath}, label, label, leakExtra)
	}
	writeLeakNote(t, projects, leakProjectNamed("N1"), "feedback", "feedback", leakExtra)
	setExcludeFile(t, "isolate "+dotPath+"\n")
	runSync(t, mem, syncOpts(projects, mem))

	var i1 []string
	for _, label := range leakLabels {
		i1 = append(i1, leakCanary("I1", label))
	}
	for _, dir := range []string{dotPath, dashPath} {
		out := recallText(t, mem, scopeAll, ProjectKey(projects, dir))
		requireCanaries(t, "caller at "+dir+", reader recall scope=all", out, i1...)
	}
	n1 := leakCallerNamed("N1").slug(projects)
	out := recallText(t, mem, scopeAll, n1)
	assertNoLeak(t, "N1", "recall scope=all", out, []string{"I1"})
	requireCanaries(t, "caller N1, reader recall scope=all", out, leakCanary("N1", "feedback"))
}

// TestIsolationExtraLongSlugSiblings: a project whose slug is longer than maxSlugLen
// fails closed. Its memory directory has Claude Code's truncated name, the first 200
// characters of the slug and a hash, and an isolate line names its real path. The
// sync isolates the directory and stores its rows in its isolated bank.
//
// Accepted consequence: the owner ALSO gets no isolated rows. ProjectKey returns the
// full 260-character slug unchanged, for the owner and for the sibling alike, and
// that slug names no bank: the bank was made from the 217-character directory name.
// The sibling shares the first 200 characters but has no directory of its own, so
// it reads nothing either. This is the fail-closed choice of ProjectKey for a slug
// over maxSlugLen, not a leak. The normal row in cc-global is the positive control.
func TestIsolationExtraLongSlugSiblings(t *testing.T) {
	home := hookFixtureEnv(t)
	projects := claudecode.ProjectsRoot(home)
	mem := centralMemory(t, home)
	owner := pathWithSlugLen(t, 260)
	ownerSlug := claudecode.Slug(owner)
	dirName := ownerSlug[:maxSlugLen] + "-" + syntheticHash
	sibling := owner[:230] + "q" + owner[231:]
	if got := claudecode.Slug(sibling); len(got) != 260 || got[:maxSlugLen] != ownerSlug[:maxSlugLen] || got == ownerSlug {
		t.Fatalf("setup: sibling slug has %d characters; want 260 sharing the first %d with the owner", len(got), maxSlugLen)
	}
	for _, label := range leakLabels {
		writeLeakFile(t, projects, dirName, leakCanary("I1", label), label, leakExtra)
	}
	writeLeakNote(t, projects, leakProjectNamed("N1"), "feedback", "feedback", leakExtra)
	setExcludeFile(t, "isolate "+owner+"\n")
	runSync(t, mem, syncOpts(projects, mem))

	var i1 []string
	for _, label := range leakLabels {
		i1 = append(i1, leakCanary("I1", label))
	}
	requireCanaries(t, "disk: isolated bank of the long directory", leakBankTexts(t, mem.Root())[IsolatedBank(dirName)], i1...)

	ownerKey, siblingKey := ProjectKey(projects, owner), ProjectKey(projects, sibling)
	if ownerKey != ownerSlug || siblingKey != claudecode.Slug(sibling) {
		t.Fatalf("ProjectKey: owner %d characters, sibling %d characters; want both unchanged", len(ownerKey), len(siblingKey))
	}
	for _, c := range []struct{ name, key string }{{"owner at its long path", ownerKey}, {"sibling at a long path", siblingKey}} {
		out := recallText(t, mem, scopeAll, c.key)
		for _, leaked := range leakedCanaries(out, []string{"I1"}) {
			t.Errorf("caller %s, reader recall scope=all: isolated canary %s returned; the fail-closed key must return none", c.name, leaked)
		}
		requireCanaries(t, "caller "+c.name+", reader recall scope=all", out, leakCanary("N1", "feedback"))
	}
}
