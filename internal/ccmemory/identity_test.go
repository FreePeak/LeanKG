package ccmemory

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/memory"
	"github.com/FreePeak/LeanKG/internal/sessionlink/claudecode"
)

// writeFile creates the parent directories of path and writes content into it.
func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// linkedWorktree lays out a main checkout and a linked worktree under one
// temp dir, with the .git file, gitdir and commondir that git itself writes.
func linkedWorktree(t *testing.T) (mainRoot, wtRoot string) {
	t.Helper()
	base := t.TempDir()
	mainRoot = filepath.Join(base, "acme-app")
	gitdir := filepath.Join(mainRoot, ".git", "worktrees", "feature")
	writeFile(t, filepath.Join(gitdir, "commondir"), "../..\n")
	writeFile(t, filepath.Join(gitdir, "gitdir"), filepath.Join(base, "acme-app-feature", ".git")+"\n")
	wtRoot = filepath.Join(base, "acme-app-feature")
	writeFile(t, filepath.Join(wtRoot, ".git"), "gitdir: "+gitdir+"\n")
	return mainRoot, wtRoot
}

// withMemoryDir creates <projectsRoot>/<slug>/memory.
func withMemoryDir(t *testing.T, projectsRoot, slug string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(projectsRoot, slug, "memory"), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestProjectKeyLinkedWorktreeResolvesToMainRoot(t *testing.T) {
	mainRoot, wtRoot := linkedWorktree(t)
	nested := filepath.Join(wtRoot, "internal", "pkg")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	got := ProjectKey(t.TempDir(), nested)
	want := claudecode.Slug(mainRoot)
	if got != want {
		t.Fatalf("ProjectKey(worktree subdir) = %q, want main-root slug %q", got, want)
	}
}

func TestProjectKeyMainRootWithMemoryWinsOverOwnSlug(t *testing.T) {
	mainRoot, wtRoot := linkedWorktree(t)
	projects := t.TempDir()
	withMemoryDir(t, projects, claudecode.Slug(mainRoot))
	withMemoryDir(t, projects, claudecode.Slug(wtRoot))
	got := ProjectKey(projects, wtRoot)
	want := claudecode.Slug(mainRoot)
	if got != want {
		t.Fatalf("ProjectKey = %q, want main-root slug %q", got, want)
	}
}

func TestProjectKeyOwnSlugWithMemoryWinsWhenMainHasNone(t *testing.T) {
	_, wtRoot := linkedWorktree(t)
	projects := t.TempDir()
	withMemoryDir(t, projects, claudecode.Slug(wtRoot))
	got := ProjectKey(projects, wtRoot)
	want := claudecode.Slug(wtRoot)
	if got != want {
		t.Fatalf("ProjectKey = %q, want own slug %q", got, want)
	}
}

func TestProjectKeyOutsideRepoUsesOwnSlug(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "notes", "scratch")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	got := ProjectKey(t.TempDir(), dir)
	want := claudecode.Slug(dir)
	if got != want {
		t.Fatalf("ProjectKey(outside repo) = %q, want own slug %q", got, want)
	}
}

func TestProjectKeyUnreadablePointerFallsThroughToOwnSlug(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "wt")
	missing := filepath.Join(t.TempDir(), "missing", "worktrees", "x")
	writeFile(t, filepath.Join(dir, ".git"), "gitdir: "+missing+"\n")
	got := ProjectKey(t.TempDir(), dir)
	want := claudecode.Slug(dir)
	if got != want {
		t.Fatalf("ProjectKey(unreadable pointer) = %q, want own slug %q", got, want)
	}
}

func TestBankForKindsSplitGlobalFromProject(t *testing.T) {
	slug := "-Users-dev-acme-app"
	project := ProjectBank(slug)
	for _, kind := range []string{"user", "feedback"} {
		if got := BankFor(kind, slug); got != GlobalBank {
			t.Errorf("BankFor(%q) = %q, want %q", kind, got, GlobalBank)
		}
	}
	for _, kind := range []string{"project", "reference", "unknown", ""} {
		if got := BankFor(kind, slug); got != project {
			t.Errorf("BankFor(%q) = %q, want project bank %q", kind, got, project)
		}
	}
}

func TestBankForProjectBankShape(t *testing.T) {
	got := ProjectBank("-Users-dev-acme-app")
	if !strings.HasPrefix(got, "cc-p-") || len(got) != len("cc-p-")+16 {
		t.Fatalf("ProjectBank = %q, want cc-p- plus 16 hex chars", got)
	}
	if got != ProjectBank("-Users-dev-acme-app") {
		t.Fatalf("ProjectBank is not deterministic")
	}
}

func TestBankForLongSharedPrefixGetsDistinctBanks(t *testing.T) {
	prefix := strings.Repeat("a", 80)
	a := BankFor("project", prefix+"-alpha")
	b := BankFor("project", prefix+"-beta")
	if a == b {
		t.Fatalf("slugs sharing an 80-char prefix got the same bank %q", a)
	}
}

func TestBankForRoundTripsThroughMemory(t *testing.T) {
	ctx := context.Background()
	m, err := memory.Open(ctx, t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Close() })

	banks := []string{GlobalBank, ProjectBank("-Users-dev-acme-app"), ProjectBank(strings.Repeat("x", 300))}
	for _, b := range banks {
		if len(b) > 64 {
			t.Fatalf("bank %q is %d chars, want <= 64", b, len(b))
		}
		row := memory.Entry{ID: DocID("-Users-dev-acme-app", "a.md"), Content: "row"}
		if err := m.RetainRaw(ctx, b, []memory.Entry{row}); err != nil {
			t.Fatalf("RetainRaw(%q): %v", b, err)
		}
	}
	listed, err := m.Banks()
	if err != nil {
		t.Fatal(err)
	}
	present := map[string]bool{}
	for _, b := range listed {
		present[b] = true
	}
	for _, b := range banks {
		if !present[b] {
			t.Errorf("bank %q did not round-trip; listed banks = %v", b, listed)
		}
	}
}

func TestDocIDShapeAndDeterminism(t *testing.T) {
	got := DocID("-Users-dev-acme-app", "project_plan.md")
	if !strings.HasPrefix(got, "ccm-") || len(got) != len("ccm-")+24 {
		t.Fatalf("DocID = %q, want ccm- plus 24 hex chars", got)
	}
	if got != DocID("-Users-dev-acme-app", "project_plan.md") {
		t.Fatalf("DocID is not deterministic")
	}
	if got == DocID("-Users-dev-acme-app", "other.md") {
		t.Fatalf("DocID ignores the file name")
	}
}

func TestDocIDSurvivesRedact(t *testing.T) {
	slugs := []string{
		"-Users-dev-acme-token",
		"-Users-dev-db-password",
		"-Users-dev-svc-secret",
	}
	files := []string{"project_plan.md", "token: rotate.md", "password=hunter22.md"}
	for _, slug := range slugs {
		for _, file := range files {
			id := DocID(slug, file)
			if got := memory.Redact(id); got != id {
				t.Errorf("Redact(%q) = %q, want unchanged", id, got)
			}
		}
	}
}

func TestIsolatedBankNames(t *testing.T) {
	got := IsolatedBank("-synthetic-dev-app")
	if !strings.HasPrefix(got, "cci-p-") {
		t.Fatalf("IsolatedBank = %q, want prefix cci-p-", got)
	}
	if strings.HasPrefix(got, "cc-") {
		t.Fatalf("IsolatedBank = %q must not carry the cc- shared prefix", got)
	}
	if len(got) != len("cci-p-")+16 {
		t.Fatalf("IsolatedBank = %q, want cci-p- plus 16 hex chars", got)
	}
	if got == ProjectBank("-synthetic-dev-app") {
		t.Fatalf("IsolatedBank equals ProjectBank for the same slug: %q", got)
	}
	if got != IsolatedBank("-synthetic-dev-app") {
		t.Fatalf("IsolatedBank is not deterministic")
	}
	if got == IsolatedBank("-synthetic-dev-other") {
		t.Fatalf("IsolatedBank ignores the slug")
	}
	if !memory.ReservedBank(got) {
		t.Fatalf("ReservedBank(%q) = false, want true", got)
	}
	if !memory.ReservedBank(IsolatedArchiveBank) {
		t.Fatalf("ReservedBank(%q) = false, want true", IsolatedArchiveBank)
	}
}

func TestRouteBankAllKinds(t *testing.T) {
	const slug = "-synthetic-dev-app"
	for _, kind := range []string{"user", "feedback", "project", "reference"} {
		if got, want := routeBank(kind, slug, false), BankFor(kind, slug); got != want {
			t.Errorf("routeBank(%q, isolated=false) = %q, want BankFor = %q", kind, got, want)
		}
		got := routeBank(kind, slug, true)
		if got != IsolatedBank(slug) {
			t.Errorf("routeBank(%q, isolated=true) = %q, want IsolatedBank = %q", kind, got, IsolatedBank(slug))
		}
		if got == GlobalBank {
			t.Errorf("routeBank(%q, isolated=true) = GlobalBank, want the isolated bank", kind)
		}
	}
}

func TestProjectKeyLongSlugFailsClosed(t *testing.T) {
	caller := pathWithSlugLen(t, 250)
	full := claudecode.Slug(caller)
	prefix := full[:maxSlugLen]

	t.Run("one long lookalike still keeps the computed slug", func(t *testing.T) {
		projects := t.TempDir()
		name := prefix + "-" + syntheticHash
		if err := os.MkdirAll(filepath.Join(projects, name), 0o755); err != nil {
			t.Fatal(err)
		}
		if got := ProjectKey(projects, caller); got != full {
			t.Fatalf("ProjectKey = %q, want computed slug %q", got, full)
		}
	})

	t.Run("no lookalike keeps the computed slug", func(t *testing.T) {
		if got := ProjectKey(t.TempDir(), caller); got != full {
			t.Fatalf("ProjectKey = %q, want computed slug %q", got, full)
		}
	})

	t.Run("two lookalikes fail closed to the computed slug", func(t *testing.T) {
		projects := t.TempDir()
		for _, name := range []string{prefix + "-aaaa", prefix + "-bbbb"} {
			if err := os.MkdirAll(filepath.Join(projects, name), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		if got := ProjectKey(projects, caller); got != full {
			t.Fatalf("ProjectKey = %q, want computed slug %q", got, full)
		}
	})

	t.Run("slug of 200 characters is unchanged by a longer lookalike", func(t *testing.T) {
		exact := pathWithSlugLen(t, maxSlugLen)
		own := claudecode.Slug(exact)
		projects := t.TempDir()
		if err := os.MkdirAll(filepath.Join(projects, own+"-0123456789abcdef"), 0o755); err != nil {
			t.Fatal(err)
		}
		if got := ProjectKey(projects, exact); got != own {
			t.Fatalf("ProjectKey = %q, want unchanged slug %q", got, own)
		}
	})

	t.Run("missing projects directory keeps the computed slug", func(t *testing.T) {
		missing := filepath.Join(t.TempDir(), "absent")
		if got := ProjectKey(missing, caller); got != full {
			t.Fatalf("ProjectKey = %q, want computed slug %q", got, full)
		}
	})

	t.Run("sibling sharing the isolated prefix does not get its directory", func(t *testing.T) {
		// The isolated project's long directory is the only lookalike under
		// projects. The sibling has no directory of its own, so it must keep
		// its full slug rather than borrow the isolated project's name.
		sibling := pathWithSlugLen(t, 260)
		siblingSlug := claudecode.Slug(sibling)
		if siblingSlug[:maxSlugLen] != prefix {
			t.Fatalf("sibling does not share the first %d characters", maxSlugLen)
		}
		projects := t.TempDir()
		isolatedDir := prefix + "-" + syntheticHash
		if err := os.MkdirAll(filepath.Join(projects, isolatedDir), 0o755); err != nil {
			t.Fatal(err)
		}
		got := ProjectKey(projects, sibling)
		if got == isolatedDir {
			t.Fatalf("ProjectKey(sibling) = isolated directory %q, want fail-closed slug", got)
		}
		if got != siblingSlug {
			t.Fatalf("ProjectKey(sibling) = %q, want computed slug %q", got, siblingSlug)
		}
	})
}
