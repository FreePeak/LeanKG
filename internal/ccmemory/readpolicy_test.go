package ccmemory

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/memory"
	"github.com/FreePeak/LeanKG/internal/sessionlink/claudecode"
)

// TestReadPolicyFailClosed: with no caller slug, or a slug that owns no isolated
// bank, no isolated bank is listed and every row of an isolated project is dropped.
// An unreadable exclude list still fails the read.
func TestReadPolicyFailClosed(t *testing.T) {
	_, mem := applySetup(t)
	seedIsolation(t, mem)

	ex, err := loadExcludeList()
	if err != nil {
		t.Fatalf("loadExcludeList: %v", err)
	}
	all := []string{GlobalBank, ProjectBank(slugNormal), IsolatedBank(slugIsoOne)}
	isoRow := memory.Entry{Metadata: map[string]any{"project": slugIsoOne}}
	normalRow := memory.Entry{Metadata: map[string]any{"project": slugNormal}}

	for _, caller := range []string{"", "-synthetic-unknown-project"} {
		pol := mustReadPolicy(t, ex, mem.Root(), caller)
		for _, scope := range []string{scopeProject, scopeGlobal, scopeAll} {
			if slices.Contains(pol.banks(scope, all), IsolatedBank(slugIsoOne)) {
				t.Errorf("caller %q scope %q: isolated bank listed", caller, scope)
			}
		}
		if pol.keep(isoRow) {
			t.Errorf("caller %q: kept a row of an isolated project", caller)
		}
		if !pol.keep(normalRow) {
			t.Errorf("caller %q: dropped a row of a normal project", caller)
		}
	}

	t.Setenv(excludeFileEnv, t.TempDir())
	if _, err := Recall(context.Background(), mem, RecallRequest{Query: "isolationprobe", Scope: scopeAll, Caller: slugIsoOne}); err == nil {
		t.Error("recall with an unreadable exclude list returned nil error, want an error")
	}
}

// TestReadPolicyAllScopeNeverListsForeignIsolatedBank: the caller's own isolated
// bank is listed under project and all. No other isolated bank is listed under any
// scope, and an empty or unknown caller lists no cci- bank under any scope.
func TestReadPolicyAllScopeNeverListsForeignIsolatedBank(t *testing.T) {
	const pathIsoThree = "/synthetic/isolated-three"
	setExcludeFile(t, "isolate "+pathIsoOne+"\nisolate "+pathIsoTwo+"\nisolate "+pathIsoThree+"\n")
	ex, err := loadExcludeList()
	if err != nil {
		t.Fatalf("loadExcludeList: %v", err)
	}
	slugIsoThree := claudecode.Slug(pathIsoThree)
	all := []string{
		GlobalBank, ProjectBank(slugNormal),
		IsolatedBank(slugIsoOne), IsolatedBank(slugIsoTwo), IsolatedBank(slugIsoThree),
	}
	isCentralIsolated := func(b string) bool { return strings.HasPrefix(b, memory.ReservedBankPrefix) }

	owner := mustReadPolicy(t, ex, t.TempDir(), slugIsoOne)
	for _, scope := range []string{scopeProject, scopeAll} {
		banks := owner.banks(scope, all)
		if !slices.Contains(banks, IsolatedBank(slugIsoOne)) {
			t.Errorf("caller I1 scope %q: banks %v miss its own isolated bank", scope, banks)
		}
		for _, foreign := range []string{IsolatedBank(slugIsoTwo), IsolatedBank(slugIsoThree)} {
			if slices.Contains(banks, foreign) {
				t.Errorf("caller I1 scope %q: banks list foreign isolated bank %s", scope, foreign)
			}
		}
	}
	if banks := owner.banks(scopeGlobal, all); slices.ContainsFunc(banks, isCentralIsolated) {
		t.Errorf("caller I1 scope global: banks %v list an isolated bank", banks)
	}

	for _, caller := range []string{"", "-synthetic-unknown-project"} {
		pol := mustReadPolicy(t, ex, t.TempDir(), caller)
		for _, scope := range []string{scopeProject, scopeGlobal, scopeAll} {
			if banks := pol.banks(scope, all); slices.ContainsFunc(banks, isCentralIsolated) {
				t.Errorf("caller %q scope %q: banks %v list an isolated bank", caller, scope, banks)
			}
		}
	}
}

// TestReadPolicyOwnIsolatedBankFirst: the owner reads its isolated bank first under
// project and all, and never under global.
func TestReadPolicyOwnIsolatedBankFirst(t *testing.T) {
	setExcludeFile(t, "isolate "+pathIsoOne+"\n")
	ex, err := loadExcludeList()
	if err != nil {
		t.Fatalf("loadExcludeList: %v", err)
	}
	all := []string{GlobalBank, ProjectBank(slugNormal), IsolatedBank(slugIsoOne)}
	owner := mustReadPolicy(t, ex, t.TempDir(), slugIsoOne)

	for _, scope := range []string{scopeProject, scopeAll} {
		if banks := owner.banks(scope, all); len(banks) == 0 || banks[0] != IsolatedBank(slugIsoOne) {
			t.Errorf("scope %q: banks %v, want the isolated bank first", scope, banks)
		}
	}
	if banks := owner.banks(scopeGlobal, all); slices.Contains(banks, IsolatedBank(slugIsoOne)) {
		t.Errorf("scope global: banks %v list the isolated bank", banks)
	}
}

// writeRegistry writes the isolated-projects registry under central, listing the
// masked form of each slug as sync stores it.
func writeRegistry(t *testing.T, central string, slugs ...string) {
	t.Helper()
	var body strings.Builder
	for _, slug := range slugs {
		body.WriteString(memory.Redact(slug) + "\n")
	}
	writeFile(t, filepath.Join(central, isolatedRegistryFile), body.String())
}

// TestRegistryUnreadableFailsClosedOnReaders: a registry that cannot be read stops
// every reader. Recall errors, naming only the registry file. The SessionStart
// hook injects nothing. Restore errors and writes nothing.
func TestRegistryUnreadableFailsClosedOnReaders(t *testing.T) {
	t.Run("recall and restore", func(t *testing.T) {
		projects, mem := applySetup(t)
		setExcludeFile(t, "")
		seedBankRow(t, mem, GlobalBank, slugOther, "feedback", "canary-normal-unreadable")
		if err := os.MkdirAll(filepath.Join(mem.Root(), isolatedRegistryFile), 0o755); err != nil {
			t.Fatal(err)
		}

		_, err := Recall(context.Background(), mem, RecallRequest{Query: "isolationprobe", Scope: scopeAll, Caller: slugNormal})
		assertNamesRegistryOnly(t, err, mem.Root(), projects)

		into := t.TempDir()
		_, err = Restore(context.Background(), mem, RestoreOptions{Projects: projects, Into: into})
		assertNamesRegistryOnly(t, err, mem.Root(), projects)
		if entries, _ := os.ReadDir(into); len(entries) != 0 {
			t.Errorf("restore wrote %d entries into the target after the registry failed", len(entries))
		}
	})

	t.Run("hook", func(t *testing.T) {
		home := hookFixtureEnv(t)
		mem := centralMemory(t, home)
		setExcludeFile(t, "")
		seedBankRow(t, mem, GlobalBank, slugOther, "feedback", "canary-normal-unreadable")
		if err := os.MkdirAll(filepath.Join(mem.Root(), isolatedRegistryFile), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := mem.Close(); err != nil {
			t.Fatal(err)
		}

		out, errw := runHook(t, home, "/synthetic/normal-project")
		if out != "" {
			t.Errorf("stdout = %q, want nothing: an unreadable registry injects nothing", out)
		}
		if !strings.Contains(errw, isolatedRegistryFile) {
			t.Errorf("stderr %q does not name %s", errw, isolatedRegistryFile)
		}
		if strings.Contains(errw, home) {
			t.Errorf("stderr %q shows the home directory", errw)
		}
	})
}

// TestMissingRegistryIsEmptyForReaders: with no registry file, recall reads as it
// did before the registry existed. A normal project keeps its cross-repository row
// and restore runs without error.
func TestMissingRegistryIsEmptyForReaders(t *testing.T) {
	_, mem := applySetup(t)
	seedIsolation(t, mem)

	res, err := Recall(context.Background(), mem, RecallRequest{Query: "isolationprobe", Scope: scopeAll, Caller: slugNormal})
	if err != nil {
		t.Fatalf("recall with no registry: %v", err)
	}
	if _, found := findRecalled(res, "canary-normal-global"); !found {
		t.Errorf("recall with no registry: normal row missing; memories=%+v", res.Memories)
	}
	if _, err := Restore(context.Background(), mem, RestoreOptions{Projects: t.TempDir(), Into: t.TempDir()}); err != nil {
		t.Errorf("restore with no registry: %v", err)
	}
}

// mustReadPolicy builds the read rule for caller under central, failing the test
// when the registry cannot be read.
func mustReadPolicy(t *testing.T, ex excludeList, central, caller string) readPolicy {
	t.Helper()
	pol, err := newReadPolicy(ex, central, caller)
	if err != nil {
		t.Fatalf("newReadPolicy: %v", err)
	}
	return pol
}

// TestKeepHonoursRegistryAfterMarkerDeleted: a project the registry lists stays
// isolated after its marker line is deleted. Its row in a shared bank is dropped for
// every other caller and kept for its owner. A project the registry does not list
// is unaffected. An excluded registry project stays excluded, even for its owner.
func TestKeepHonoursRegistryAfterMarkerDeleted(t *testing.T) {
	setExcludeFile(t, "# marker line deleted\n")
	central := t.TempDir()
	writeRegistry(t, central, slugIsoOne)
	ex, err := loadExcludeList()
	if err != nil {
		t.Fatalf("loadExcludeList: %v", err)
	}
	stale := memory.Entry{Metadata: map[string]any{"project": memory.Redact(slugIsoOne)}}
	normal := memory.Entry{Metadata: map[string]any{"project": slugNormal}}

	for _, caller := range []string{slugNormal, slugIsoTwo, ""} {
		pol := mustReadPolicy(t, ex, central, caller)
		if pol.keep(stale) {
			t.Errorf("caller %q: kept a stale row of a registry project", caller)
		}
		if !pol.keep(normal) {
			t.Errorf("caller %q: dropped a row of a project the registry does not list", caller)
		}
	}
	if owner := mustReadPolicy(t, ex, central, slugIsoOne); !owner.keep(stale) {
		t.Error("owner: dropped its own stale row")
	}

	setExcludeFile(t, "# marker line deleted\n"+pathIsoOne+"\n")
	ex, err = loadExcludeList()
	if err != nil {
		t.Fatalf("loadExcludeList: %v", err)
	}
	if owner := mustReadPolicy(t, ex, central, slugIsoOne); owner.keep(stale) {
		t.Error("owner of an excluded registry project: kept its row, want it excluded")
	}
}
