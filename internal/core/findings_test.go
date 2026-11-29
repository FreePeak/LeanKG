package core

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/FreePeak/LeanKG/internal/githistory"
	"github.com/FreePeak/LeanKG/internal/gitobj"
	"github.com/FreePeak/LeanKG/internal/gitobj/gittest"
	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/store"
)

// fnElement is a function element of core.go spanning lines start to end.
func fnElement(qn string, start, end int) store.Element {
	return store.Element{QualifiedName: qn, ElementType: "function", FilePath: "core.go", LineStart: start, LineEnd: end}
}

func findingByID(t *testing.T, got []Finding, id string) Finding {
	t.Helper()
	for _, f := range got {
		if f.ID == id {
			return f
		}
	}
	t.Fatalf("no finding %q in %+v", id, got)
	return Finding{}
}

func TestClipToHunksKeepsTheFirstOverlap(t *testing.T) {
	el := fnElement("core.go::Core", 3, 7)
	if got, ok := clipToHunks(el, []gitobj.LineRange{{Start: 1, End: 2}, {Start: 6, End: 6}}); !ok || got != (gitobj.LineRange{Start: 6, End: 6}) {
		t.Fatalf("clip = %+v ok=%v, want 6-6", got, ok)
	}
	if _, ok := clipToHunks(el, []gitobj.LineRange{{Start: 9, End: 10}}); ok {
		t.Fatalf("a hunk past the element must not overlap it")
	}
}

func TestFormatWhereUsesLineOrRange(t *testing.T) {
	if got := formatWhere("core.go", gitobj.LineRange{Start: 6, End: 6}); got != "core.go:6" {
		t.Fatalf("single line = %q, want core.go:6", got)
	}
	if got := formatWhere("core.go", gitobj.LineRange{Start: 3, End: 7}); got != "core.go:3-7" {
		t.Fatalf("range = %q, want core.go:3-7", got)
	}
}

func TestBuildFindingsKindsSevAndWhere(t *testing.T) {
	core := fnElement("core.go::Core", 3, 7)
	big := fnElement("core.go::Big", 9, 20)
	covered := fnElement("core.go::Covered", 22, 24)
	testCaller := store.Element{QualifiedName: "lib_test.go::TestCovered", FilePath: "lib_test.go", LineStart: 5}
	files := []findingFile{{
		Path:  "core.go",
		Hunks: []gitobj.LineRange{{Start: 6, End: 6}},
		Elements: []findingElement{
			{Element: core, Clip: gitobj.LineRange{Start: 6, End: 6}, Dependents: 1},
			{Element: big, Clip: gitobj.LineRange{Start: 10, End: 10}, Dependents: 12},
			{Element: covered, Clip: gitobj.LineRange{Start: 22, End: 24}, Callers: []store.Element{testCaller}},
		},
		Partners: []githistory.Partner{
			{Path: "other.go", Count: 3},
			{Path: "rare.go", Count: 2},
			{Path: "lib.go", Count: 5},
		},
	}}
	changed := map[string]bool{"core.go": true, "lib.go": true}

	got, _ := buildFindings(files, changed, 50)

	want := map[string]struct{ sev, where string }{
		"cochange-core-go-other-go": {"low", "core.go:6"},
		"impact-core-go-core":       {"low", "core.go:6"},
		"untested-core-go-core":     {"med", "core.go:6"},
		"impact-core-go-big":        {"med", "core.go:10"},
		"untested-core-go-big":      {"high", "core.go:10"},
		"tested-core-go-covered":    {"ok", "core.go:22-24"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d findings, want %d: %+v", len(got), len(want), got)
	}
	for id, w := range want {
		f := findingByID(t, got, id)
		if f.Sev != w.sev || f.Where != w.where {
			t.Errorf("%s: sev=%q where=%q, want sev=%q where=%q", id, f.Sev, f.Where, w.sev, w.where)
		}
	}
}

func TestBuildFindingsNoDependentsNoCallersIsSilent(t *testing.T) {
	files := []findingFile{{
		Path:     "core.go",
		Hunks:    []gitobj.LineRange{{Start: 3, End: 7}},
		Elements: []findingElement{{Element: fnElement("core.go::Lonely", 3, 7), Clip: gitobj.LineRange{Start: 3, End: 7}}},
	}}
	got, _ := buildFindings(files, map[string]bool{"core.go": true}, 50)
	if len(got) != 1 || got[0].ID != "untested-core-go-lonely" || got[0].Sev != "med" {
		t.Fatalf("a function with no callers and no dependents is untested only: %+v", got)
	}
}

func TestBuildFindingsSortsByPathLineKindAndCapsAtLimit(t *testing.T) {
	files := []findingFile{
		{Path: "b.go", Hunks: []gitobj.LineRange{{Start: 2, End: 2}}, Elements: []findingElement{
			{Element: fnElement("b.go::Two", 2, 2), Clip: gitobj.LineRange{Start: 2, End: 2}, Dependents: 1},
		}},
		{Path: "a.go", Hunks: []gitobj.LineRange{{Start: 5, End: 5}}, Elements: []findingElement{
			{Element: fnElement("a.go::Five", 5, 5), Clip: gitobj.LineRange{Start: 5, End: 5}, Dependents: 1},
		}},
	}
	got, _ := buildFindings(files, map[string]bool{"a.go": true, "b.go": true}, 50)
	var ids []string
	for _, f := range got {
		ids = append(ids, f.ID)
	}
	if strings.Join(ids, ",") != "impact-a-go-five,untested-a-go-five,impact-b-go-two,untested-b-go-two" {
		t.Fatalf("order = %v", ids)
	}
	if capped, _ := buildFindings(files, nil, 1); len(capped) != 1 || capped[0].ID != "impact-a-go-five" {
		t.Fatalf("limit 1 = %+v, want the first finding only", capped)
	}
}

func TestBuildFindingsGivesSameNamedElementsDistinctIDs(t *testing.T) {
	sameName := func(path string) findingFile {
		return findingFile{Path: path, Hunks: []gitobj.LineRange{{Start: 2, End: 2}}, Elements: []findingElement{
			{Element: store.Element{QualifiedName: "Core", ElementType: "function", FilePath: path, LineStart: 2, LineEnd: 2}, Clip: gitobj.LineRange{Start: 2, End: 2}, Dependents: 1},
		}}
	}
	files := []findingFile{sameName("a.go"), sameName("b.go")}
	idsOf := func() []string {
		var ids []string
		got, _ := buildFindings(files, nil, 50)
		for _, f := range got {
			ids = append(ids, f.ID)
		}
		return ids
	}
	first := strings.Join(idsOf(), ",")
	if first != "impact-core,untested-core,impact-core-2,untested-core-2" {
		t.Fatalf("ids = %s, want the first keeps its id and later duplicates get -2", first)
	}
	if again := strings.Join(idsOf(), ","); again != first {
		t.Fatalf("ids changed between runs: %s then %s", first, again)
	}
}

func TestBuildFindingsSkipsElementsInTestFiles(t *testing.T) {
	lonely := func(path string) []findingFile {
		el := store.Element{QualifiedName: path + "::Lonely", ElementType: "function", FilePath: path, LineStart: 3, LineEnd: 7}
		return []findingFile{{Path: path, Hunks: []gitobj.LineRange{{Start: 3, End: 7}}, Elements: []findingElement{
			{Element: el, Clip: gitobj.LineRange{Start: 3, End: 7}},
		}}}
	}
	if got, _ := buildFindings(lonely("foo_test.go"), nil, 50); len(got) != 0 {
		t.Fatalf("an element in a test file must not be tested or untested: %+v", got)
	}
	got, _ := buildFindings(lonely("foo.go"), nil, 50)
	if len(got) != 1 || got[0].ID != "untested-foo-go-lonely" {
		t.Fatalf("the same element in a source file must stay untested: %+v", got)
	}
}

func TestBuildFindingsCountsFindingsBeforeTheLimit(t *testing.T) {
	files := []findingFile{{
		Path:     "a.go",
		Hunks:    []gitobj.LineRange{{Start: 2, End: 2}},
		Elements: []findingElement{{Element: fnElement("a.go::Five", 2, 2), Clip: gitobj.LineRange{Start: 2, End: 2}, Dependents: 1}},
		Partners: []githistory.Partner{{Path: "b.go", Count: 3}},
	}}
	got, total := buildFindings(files, map[string]bool{"a.go": true}, 2)
	if len(got) != 2 || total != 3 {
		t.Fatalf("limit 2 = %d findings, total %d; want 2 findings of 3 total", len(got), total)
	}
}

func TestCoChangeKeepsTheTopThreeSourcePartners(t *testing.T) {
	partners := []githistory.Partner{
		{Path: "z.go", Count: 3},
		{Path: "docs/prd.md", Count: 9},
		{Path: "y.go", Count: 3},
		{Path: "b_test.go", Count: 4},
		{Path: "testdata/golden/status.json", Count: 7},
		{Path: "a.go", Count: 5},
	}
	cochangeIDs := func(changed map[string]bool) string {
		files := []findingFile{{Path: "core.go", Hunks: []gitobj.LineRange{{Start: 6, End: 6}}, Partners: partners}}
		got, _ := buildFindings(files, changed, 50)
		var ids []string
		for _, f := range got {
			if strings.HasPrefix(f.ID, "cochange-") {
				ids = append(ids, f.ID)
			}
		}
		return strings.Join(ids, ",")
	}
	if got := cochangeIDs(map[string]bool{"core.go": true}); got != "cochange-core-go-a-go,cochange-core-go-b-test-go,cochange-core-go-y-go" {
		t.Fatalf("partners = %s, want a.go 5, b_test.go 4 and y.go 3 (docs and testdata excluded, z.go loses the path tie)", got)
	}
	if got := cochangeIDs(map[string]bool{"core.go": true, "a.go": true}); got != "cochange-core-go-b-test-go,cochange-core-go-y-go,cochange-core-go-z-go" {
		t.Fatalf("partners = %s, want a partner in the diff skipped without taking a slot", got)
	}
}

func TestBuildFindingsEmptyIsNotNil(t *testing.T) {
	got, _ := buildFindings(nil, nil, 50)
	if got == nil || len(got) != 0 {
		t.Fatalf("empty input = %#v, want a non-nil empty slice", got)
	}
}

// findingsRepo is seedFindingsRepo with its git history imported.
func findingsRepo(t *testing.T) (*Engine, string, string) {
	t.Helper()
	return seedFindingsRepo(t, true)
}

// seedFindingsRepo builds the repository the handler tests read and returns an
// engine over an index of its HEAD, plus the base commit (HEAD after the
// fourth commit). core.go, other.go and lib.go change in the head commit, and
// use.go gets an uncommitted edit after the index ran. importHistory decides
// whether the git history is imported.
func seedFindingsRepo(t *testing.T, importHistory bool) (*Engine, string, string) {
	t.Helper()
	gittest.SkipWithoutGit(t)
	dir := t.TempDir()
	gittest.Git(t, dir, "init", "-q")
	commit := func(msg string, files map[string]string) {
		for name, body := range files {
			gittest.WriteFile(t, dir, name, body)
		}
		gittest.Git(t, dir, "add", "-A")
		gittest.Git(t, dir, "commit", "-q", "-m", msg)
	}
	commit("first", map[string]string{
		"core.go":     coreSrc("a + b", 1),
		"other.go":    otherSrc(1),
		"lib.go":      libSrc("2", "3"),
		"lib_test.go": libTestSrc,
		"use.go":      useSrc(""),
	})
	commit("second", map[string]string{"core.go": coreSrc("a + b", 2), "other.go": otherSrc(2)})
	commit("third", map[string]string{"core.go": coreSrc("a + b", 3), "other.go": otherSrc(3)})
	commit("fourth", map[string]string{"core.go": coreSrc("a + b", 4), "other.go": otherSrc(4)})
	base := gittest.Git(t, dir, "rev-parse", "HEAD")
	commit("head", map[string]string{
		"core.go": coreSrc("a * b", 4),
		"lib.go":  libSrc("20", "30"),
		"use.go":  useSrc("// reviewed\n"),
	})

	ctx := context.Background()
	st, err := store.OpenBackend(ctx, store.OpenOptions{DBPath: filepath.Join(t.TempDir(), "leankg.db"), Mode: store.RW})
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
	e := New(st, Options{ProjectDir: dir})
	if importHistory {
		if _, err := e.Import(ctx, ImportRequest{Action: "git"}); err != nil {
			t.Fatal(err)
		}
	}
	// An uncommitted edit to a file in the diff: findings must skip it.
	gittest.WriteFile(t, dir, "use.go", useSrc("// reviewed\n// wip\n"))
	return e, dir, base
}

func coreSrc(ret string, rev int) string {
	return fmt.Sprintf("package app\n\nfunc Core() int {\n\ta := 1\n\tb := 2\n\treturn %s\n}\n// rev %d\n", ret, rev)
}

func otherSrc(rev int) string {
	return fmt.Sprintf("package app\n\nvar Other = 1\n// rev %d\n", rev)
}

func libSrc(two, three string) string {
	return fmt.Sprintf("package app\n\nfunc Tested() int {\n\treturn %s\n}\n\nfunc Lonely() int {\n\treturn %s\n}\n", two, three)
}

func useSrc(tail string) string {
	return "package app\n\nfunc UseCore() int {\n\treturn Core()\n}\n" + tail
}

const libTestSrc = "package app\n\nimport \"testing\"\n\nfunc TestTested(t *testing.T) {\n\t_ = Tested()\n}\n"

// findingsOf runs the findings action and returns its findings.
func findingsOf(t *testing.T, e *Engine, args map[string]any, limit int) map[string]any {
	t.Helper()
	out, err := e.Query(context.Background(), QueryRequest{Action: "findings", Limit: limit, Args: args})
	if err != nil {
		t.Fatalf("findings: %v", err)
	}
	return out
}

func TestFindingsReportsEachKindAtItsHunk(t *testing.T) {
	e, dir, base := findingsRepo(t)
	out := findingsOf(t, e, map[string]any{"base": base}, 0)

	got, ok := out["findings"].([]Finding)
	if !ok {
		t.Fatalf("findings = %T, want []Finding", out["findings"])
	}
	want := []string{
		"low cochange core.go:6",
		"low impact core.go:6",
		"med untested core.go:6",
		"low impact lib.go:4",
		"ok tested lib.go:4",
		"med untested lib.go:8",
	}
	var have []string
	for _, f := range got {
		kind, _, _ := strings.Cut(f.ID, "-")
		have = append(have, fmt.Sprintf("%s %s %s", f.Sev, kind, f.Where))
	}
	sort.Strings(have)
	sort.Strings(want)
	if strings.Join(have, "|") != strings.Join(want, "|") {
		t.Fatalf("findings =\n%s\nwant\n%s", strings.Join(have, "\n"), strings.Join(want, "\n"))
	}
	if !strings.Contains(out["checked"].(string), "skipped 1 dirty") {
		t.Errorf("checked = %q, want it to count the one dirty file skipped", out["checked"])
	}
	if strings.Contains(out["checked"].(string), "showing") {
		t.Errorf("checked = %q, an uncut answer must not say it was cut", out["checked"])
	}
	if out["commit"] != gittest.Git(t, dir, "rev-parse", "HEAD") {
		t.Errorf("commit = %v, want the head commit", out["commit"])
	}
	for _, f := range got {
		if f.ID == "tested-"+findingSlug("lib.go::Tested") && !strings.Contains(f.Proof, "lib_test.go:5") {
			t.Errorf("tested proof = %q, want the test caller lib_test.go:5", f.Proof)
		}
	}
}

func TestFindingsLimitCapsTheList(t *testing.T) {
	e, _, base := findingsRepo(t)
	out := findingsOf(t, e, map[string]any{"base": base}, 2)
	if got := out["findings"].([]Finding); len(got) != 2 {
		t.Fatalf("limit 2 returned %d findings", len(got))
	}
	if checked := out["checked"].(string); !strings.Contains(checked, "showing 2 of 6 findings (limit 2)") {
		t.Errorf("checked = %q, want it to say the answer was cut to 2 of 6", checked)
	}
}

func TestFindingsEmptyDiffIsEmptyNotNull(t *testing.T) {
	e, _, _ := findingsRepo(t)
	out := findingsOf(t, e, map[string]any{"base": "HEAD"}, 0)
	got, ok := out["findings"].([]Finding)
	if !ok || got == nil || len(got) != 0 {
		t.Fatalf("empty diff findings = %#v, want a non-nil empty slice", out["findings"])
	}
	if _, has := out["guidance"]; has {
		t.Errorf("an answered empty diff needs no guidance, got %v", out["guidance"])
	}
}

func TestFindingsStaleIndexAnswersWithGuidance(t *testing.T) {
	gittest.SkipWithoutGit(t)
	dir := t.TempDir()
	gittest.Git(t, dir, "init", "-q")
	gittest.WriteFile(t, dir, "a.go", "package a\n\nfunc A() int { return 1 }\n")
	gittest.Git(t, dir, "add", "-A")
	gittest.Git(t, dir, "commit", "-q", "-m", "first")
	ctx := context.Background()
	st, err := store.OpenBackend(ctx, store.OpenOptions{DBPath: filepath.Join(t.TempDir(), "leankg.db"), Mode: store.RW})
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
	// The tree moves on without a re-index.
	gittest.WriteFile(t, dir, "a.go", "package a\n\nfunc A() int { return 2 }\n")
	gittest.Git(t, dir, "add", "-A")
	gittest.Git(t, dir, "commit", "-q", "-m", "second")
	e := New(st, Options{ProjectDir: dir})

	out := findingsOf(t, e, map[string]any{"base": "HEAD~1"}, 0)
	if got := out["findings"].([]Finding); len(got) != 0 {
		t.Fatalf("a stale index must not guess: findings = %+v", got)
	}
	g, _ := out["guidance"].(string)
	if !strings.Contains(g, "import") || !strings.Contains(g, "repo") {
		t.Fatalf("guidance = %q, want it to name import with action repo", g)
	}
	if !strings.Contains(g, "--head") {
		t.Fatalf("guidance = %q, want it to say to leave --head unset (findings reads only the indexed commit)", g)
	}
	if out["commit"] != gittest.Git(t, dir, "rev-parse", "HEAD") {
		t.Errorf("commit = %v, want the head commit even when stale", out["commit"])
	}
}

func TestFindingsCheckedSaysWhetherHistoryWasImported(t *testing.T) {
	const imported = "co-change checked from imported git history"
	const notImported = "co-change not checked: no git history imported"

	e, _, base := findingsRepo(t)
	checked := findingsOf(t, e, map[string]any{"base": base}, 0)["checked"].(string)
	if !strings.Contains(checked, imported) || strings.Contains(checked, notImported) {
		t.Errorf("with history imported, checked = %q, want %q", checked, imported)
	}

	e, _, base = seedFindingsRepo(t, false)
	out := findingsOf(t, e, map[string]any{"base": base}, 0)
	checked = out["checked"].(string)
	if !strings.Contains(checked, notImported) || strings.Contains(checked, imported) {
		t.Errorf("without history, checked = %q, want %q", checked, notImported)
	}
	for _, f := range out["findings"].([]Finding) {
		if strings.HasPrefix(f.ID, "cochange-") {
			t.Errorf("without history no cochange finding may be emitted, got %s", f.ID)
		}
	}
}

func TestFindingsRequiresBase(t *testing.T) {
	e, _, _ := findingsRepo(t)
	if _, err := e.Query(context.Background(), QueryRequest{Action: "findings"}); err == nil {
		t.Fatal("findings without args.base must be refused")
	}
}

// findingsSentence splits claim and ask text into sentences at a full stop,
// question mark or exclamation mark followed by a space or the end.
var findingsSentence = regexp.MustCompile(`[.?!](\s+|$)`)

var (
	findingsWhere = regexp.MustCompile(`^.+:\d+(-\d+)?$`)
	findingsID    = regexp.MustCompile(`^[a-z]+(-[a-z0-9]+)+$`)
)

// TestFindingsContract pins the field contract quoted from the storybook skill's
// FINDINGS.md: the top-level keys, the per-finding keys, the sev enum, the where
// format, the writing rules (20 words or fewer per sentence, an ask that starts
// with "Your decision:", an unproven claim marked "assumed") and a unique id.
func TestFindingsContract(t *testing.T) {
	e, _, base := findingsRepo(t)
	out := findingsOf(t, e, map[string]any{"base": base}, 0)

	for _, key := range []string{"tool", "ran", "commit", "checked", "findings"} {
		if _, ok := out[key]; !ok {
			t.Errorf("top-level key %q missing", key)
		}
	}
	if out["tool"] != "leankg" {
		t.Errorf("tool = %v, want leankg", out["tool"])
	}
	if _, err := time.Parse(time.RFC3339, out["ran"].(string)); err != nil {
		t.Errorf("ran = %v is not RFC3339: %v", out["ran"], err)
	}
	if !regexp.MustCompile(`^[0-9a-f]{40}$`).MatchString(out["commit"].(string)) {
		t.Errorf("commit = %v is not a full sha", out["commit"])
	}
	findings, ok := out["findings"].([]Finding)
	if !ok || findings == nil {
		t.Fatalf("findings = %#v, want a non-nil list", out["findings"])
	}
	if len(findings) == 0 {
		t.Fatal("the seeded repository must yield findings for the contract to bite")
	}

	seen := map[string]bool{}
	for _, f := range findings {
		raw, _ := json.Marshal(f)
		var keys map[string]any
		_ = json.Unmarshal(raw, &keys)
		if len(keys) != 6 {
			t.Errorf("finding %s has keys %v, want exactly id, where, claim, proof, sev, ask", f.ID, keys)
		}
		if seen[f.ID] {
			t.Errorf("id %q is not unique", f.ID)
		}
		seen[f.ID] = true
		if !findingsID.MatchString(f.ID) {
			t.Errorf("id %q is not kind plus a slug", f.ID)
		}
		if !findingsWhere.MatchString(f.Where) {
			t.Errorf("where %q is not path:line or path:from-to", f.Where)
		}
		switch f.Sev {
		case "high", "med", "low", "ok":
		default:
			t.Errorf("finding %s sev %q is not high|med|low|ok", f.ID, f.Sev)
		}
		for name, text := range map[string]string{"claim": f.Claim, "ask": f.Ask} {
			for _, s := range findingsSentence.Split(text, -1) {
				if n := len(strings.Fields(s)); n > 20 {
					t.Errorf("finding %s %s sentence has %d words, want 20 or fewer: %q", f.ID, name, n, s)
				}
			}
		}
		if !strings.HasPrefix(f.Ask, "Your decision:") || !strings.HasSuffix(f.Ask, "?") {
			t.Errorf("finding %s ask %q must start with \"Your decision:\" and end with a question mark", f.ID, f.Ask)
		}
		if !strings.Contains(f.Claim, "assumed") && !strings.Contains(f.Claim, "claim, not proven") {
			t.Errorf("finding %s claim %q is unproven but carries no assumed marker", f.ID, f.Claim)
		}
	}
}

// A base that starts with a dash must be refused and must not write a file:
// git reads --output=<path> as an option and writes the diff there.
func TestFindingsRefusesDashBaseWithoutWriting(t *testing.T) {
	e, _, _ := findingsRepo(t)
	out := filepath.Join(t.TempDir(), "patch.diff")
	_, err := e.Query(context.Background(), QueryRequest{Action: "findings", Args: map[string]any{"base": "--output=" + out}})
	if err == nil {
		t.Fatal("findings with base --output=... must be refused")
	}
	if _, statErr := os.Stat(out); !os.IsNotExist(statErr) {
		t.Fatalf("findings wrote %s (stat err %v), want no file", out, statErr)
	}
}
