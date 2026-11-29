package ccmemory

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/embed"
	"github.com/FreePeak/LeanKG/internal/memory"
	"github.com/FreePeak/LeanKG/internal/sessionlink/claudecode"
)

// The leak matrix uses five synthetic projects. N1 and N2 are normal. I1 and I2
// sit under one isolate line that names their common ancestor, as the user's
// real entries do. E1 is excluded by a plain line. Every path is synthetic.
const (
	leakRoot       = "/synthetic/leak-root"
	leakIsoOne     = leakRoot + "/iso-one"
	leakIsoTwo     = leakRoot + "/iso-two"
	leakNormalOne  = "/synthetic/leak-normal-one"
	leakNormalTwo  = "/synthetic/leak-normal-two"
	leakExcluded   = "/synthetic/leak-excluded"
	leakMissingDir = "/synthetic/leak-missing-dir"

	leakProbe = "leakprobe" // every body holds it, so one query reaches every row
	leakExtra = "synthetic note"
	leakGone  = "gone" // label of the memory each project with gone set writes, then deletes
)

// leakProject is one synthetic project. gone marks the projects that also write
// a memory and delete it before the last sync, so the archive banks hold rows.
type leakProject struct {
	name, path string
	gone       bool
}

var leakProjects = []leakProject{
	{name: "N1", path: leakNormalOne, gone: true},
	{name: "N2", path: leakNormalTwo},
	{name: "I1", path: leakIsoOne, gone: true},
	{name: "I2", path: leakIsoTwo, gone: true},
	{name: "E1", path: leakExcluded},
}

// leakLabels are the four memory kinds, and the type each file is written with.
var leakLabels = []string{"user", "feedback", "project", "reference"}

// leakProtected are the projects whose canaries a foreign caller must never see.
var leakProtected = []string{"I1", "I2", "E1"}

// leakCaller is one reader of the matrix. owner is the project the caller
// belongs to; it is empty for the empty caller and for a directory with no project.
type leakCaller struct {
	name, dir, owner string
}

var leakCallers = []leakCaller{
	{name: "N1", dir: leakNormalOne, owner: "N1"},
	{name: "N2", dir: leakNormalTwo, owner: "N2"},
	{name: "I1", dir: leakIsoOne, owner: "I1"},
	{name: "I2", dir: leakIsoTwo, owner: "I2"},
	{name: "empty"},
	{name: "nonexistent", dir: leakMissingDir},
}

// slug is the project slug the caller passes to a read. It is empty for the empty caller.
func (c leakCaller) slug(projects string) string {
	if c.dir == "" {
		return ""
	}
	return ProjectKey(projects, c.dir)
}

// foreign lists the protected projects whose canaries c must not see.
func (c leakCaller) foreign() []string {
	var out []string
	for _, p := range leakProtected {
		if p != c.owner {
			out = append(out, p)
		}
	}
	return out
}

// leakIsolatedNames are the isolated projects. Their slugs and bank names must not
// reach a caller that does not own them. E1 is excluded and has no bank, so only
// its canaries are checked.
var leakIsolatedNames = []string{"I1", "I2"}

// foreignIsolated lists the isolated projects c does not own.
func (c leakCaller) foreignIsolated() []leakProject {
	var out []leakProject
	for _, name := range leakIsolatedNames {
		if name != c.owner {
			out = append(out, leakProjectNamed(name))
		}
	}
	return out
}

func leakProjectNamed(name string) leakProject {
	for _, p := range leakProjects {
		if p.name == name {
			return p
		}
	}
	panic("no leak project " + name)
}

func leakCallerNamed(name string) leakCaller {
	for _, c := range leakCallers {
		if c.name == name {
			return c
		}
	}
	panic("no leak caller " + name)
}

// leakCanary is the unique string in every body of one project and kind.
func leakCanary(project, label string) string { return "CANARY-" + project + "-" + label }

// leakFileName is the memory file name that holds canary.
func leakFileName(canary string) string { return strings.ToLower(canary) + ".md" }

var leakCanaryPattern = regexp.MustCompile(`CANARY-(N1|N2|I1|I2|E1)-[a-z0-9]+`)

// leakedCanaries returns each canary in text that belongs to one of the foreign
// projects, once. A canary is a synthetic string and may be named in a message;
// the memory text around it never is.
func leakedCanaries(text string, foreign []string) []string {
	var out []string
	for _, c := range leakCanaryPattern.FindAllString(text, -1) {
		owner := strings.Split(c, "-")[1]
		if slices.Contains(foreign, owner) && !slices.Contains(out, c) {
			out = append(out, c)
		}
	}
	return out
}

func assertNoLeak(t *testing.T, caller, reader, text string, foreign []string) {
	t.Helper()
	for _, c := range leakedCanaries(text, foreign) {
		t.Errorf("caller %s, reader %s: canary %s of a project the caller does not own leaked", caller, reader, c)
	}
}

// assertNoForeignName fails when text holds the raw or masked (memory.Redact) slug
// of an isolated project c does not own. It also fails on the bank marker cci-p-
// unless c is an isolated owner: an isolated owner's Banks list names its own bank
// by design, so owners are not asserted on for the marker.
func assertNoForeignName(t *testing.T, c leakCaller, reader, text string) {
	t.Helper()
	lower := strings.ToLower(text)
	if !slices.Contains(leakIsolatedNames, c.owner) && strings.Contains(lower, "cci-p-") {
		t.Errorf("caller %s, reader %s: the bank marker cci-p- of an isolated project leaked", c.name, reader)
	}
	for _, p := range c.foreignIsolated() {
		raw := claudecode.Slug(p.path)
		for _, form := range []string{raw, memory.Redact(raw)} {
			if strings.Contains(lower, strings.ToLower(form)) {
				t.Errorf("caller %s, reader %s: the slug of isolated project %s leaked", c.name, reader, p.name)
				break
			}
		}
	}
}

// requireCanaries fails when a positive control does not carry its canaries.
func requireCanaries(t *testing.T, label, text string, want ...string) {
	t.Helper()
	for _, c := range want {
		if !strings.Contains(text, c) {
			t.Errorf("%s: canary %s missing; the positive control is empty", label, c)
		}
	}
}

// writeLeakNote writes one memory file of project p. The name and the body both
// carry the canary, so a reader that shows either one shows the canary.
func writeLeakNote(t *testing.T, projects string, p leakProject, label, typ, extra string) {
	t.Helper()
	writeLeakFile(t, projects, claudecode.Slug(p.path), leakCanary(p.name, label), typ, extra)
}

// writeLeakFile writes one memory file of the project directory dirSlug, holding
// canary in its name and its body.
func writeLeakFile(t *testing.T, projects, dirSlug, canary, typ, extra string) {
	t.Helper()
	body := leakProbe + " " + extra + " " + canary
	content := "---\nname: " + canary + "\ndescription: leak matrix note\ntype: " + typ + "\n---\n" + body + "\n"
	writeFile(t, memFile(projects, dirSlug, leakFileName(canary)), content)
}

// leakFixture is one matrix run: a temp home holding the five projects, a central
// memory synced from them, and the output of every reader by reader and caller.
type leakFixture struct {
	home, projects string
	mem            *memory.Memory
	outputs        map[string]string // "reader|caller" -> the output the reader gave
}

// newLeakFixture writes every kind for every project, with extra in each body. It
// syncs, deletes the gone memories and syncs again, so the archive banks hold rows.
func newLeakFixture(t *testing.T, extra string) *leakFixture {
	t.Helper()
	home := hookFixtureEnv(t)
	fx := &leakFixture{home: home, projects: claudecode.ProjectsRoot(home), mem: centralMemory(t, home), outputs: map[string]string{}}
	for _, p := range leakProjects {
		for _, label := range leakLabels {
			writeLeakNote(t, fx.projects, p, label, label, extra)
		}
		if p.gone {
			writeLeakNote(t, fx.projects, p, leakGone, "project", extra)
		}
	}
	setExcludeFile(t, "isolate "+leakRoot+"\n"+leakExcluded+"\n")
	runSync(t, fx.mem, syncOpts(fx.projects, fx.mem))
	for _, p := range leakProjects {
		if p.gone {
			gone := memFile(fx.projects, claudecode.Slug(p.path), leakFileName(leakCanary(p.name, leakGone)))
			if err := os.Remove(gone); err != nil {
				t.Fatal(err)
			}
		}
	}
	runSync(t, fx.mem, syncOpts(fx.projects, fx.mem))
	return fx
}

// leakBankTexts maps each bank file under root/banks to its raw content, keyed by
// bank name. The files are read as they are on disk.
func leakBankTexts(t *testing.T, root string) map[string]string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(root, "banks"))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".jsonl") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(root, "banks", e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		out[strings.TrimSuffix(e.Name(), ".jsonl")] = string(data)
	}
	return out
}

// leakIndexText returns every column of every full-text row of the memory index.
func leakIndexText(t *testing.T, mem *memory.Memory) string {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(mem.Root(), "index.db"))
	if err != nil {
		t.Fatalf("open index.db: %v", err)
	}
	defer db.Close()
	rows, err := db.Query(`SELECT COALESCE(bank,''), COALESCE(path,''), COALESCE(doc,''), COALESCE(body,'') FROM memory_fts`)
	if err != nil {
		t.Fatalf("read memory_fts: %v", err)
	}
	defer rows.Close()
	var b strings.Builder
	for rows.Next() {
		var bank, path, doc, body string
		if err := rows.Scan(&bank, &path, &doc, &body); err != nil {
			t.Fatalf("scan memory_fts: %v", err)
		}
		fmt.Fprintf(&b, "%s\n%s\n%s\n%s\n", bank, path, doc, body)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate memory_fts: %v", err)
	}
	return b.String()
}

// leakTreeText returns the content of every file under root.
func leakTreeText(t *testing.T, root string) string {
	t.Helper()
	var b strings.Builder
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		b.Write(data)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// assertLeakDisk checks the bank files as they are on disk. Shared banks (cc-global,
// cc-p-, ccarchive) hold no canary of an isolated or excluded project. Isolated
// banks (cci-p-, cci-archive) hold only isolated canaries. The positive controls
// must hold: each isolated project's bank and the archives carry its rows.
func assertLeakDisk(t *testing.T, fx *leakFixture) {
	t.Helper()
	files := leakBankTexts(t, fx.mem.Root())
	for name, text := range files {
		foreign := leakProtected
		if name == IsolatedArchiveBank || strings.HasPrefix(name, IsolatedBankPrefix) {
			foreign = []string{"N1", "N2", "E1"}
		}
		for _, c := range leakedCanaries(text, foreign) {
			t.Errorf("disk: bank file %s holds canary %s of a project it must not hold", name, c)
		}
	}
	var i1, i2 []string
	for _, label := range append(slices.Clone(leakLabels), leakGone) {
		i1 = append(i1, leakCanary("I1", label))
		i2 = append(i2, leakCanary("I2", label))
	}
	requireCanaries(t, "disk: isolated bank of I1", files[IsolatedBank(claudecode.Slug(leakIsoOne))], i1[:4]...)
	requireCanaries(t, "disk: isolated bank of I2", files[IsolatedBank(claudecode.Slug(leakIsoTwo))], i2[:4]...)
	requireCanaries(t, "disk: isolated archive", files[IsolatedArchiveBank], leakCanary("I1", leakGone), leakCanary("I2", leakGone))
	requireCanaries(t, "disk: shared archive", files[ArchiveBank], leakCanary("N1", leakGone))
}

// leakReader is one read of the central memory. run returns everything the read
// printed or wrote, for the caller c.
type leakReader struct {
	name string
	// admin marks an administrative CLI-style reader. The migrate inventory and
	// verify output list every project and bank for the local administrator, so
	// they are exempt from the foreign-name check (cci-p- and isolated slugs). They
	// are not exempt from the canary check.
	admin bool
	run   func(t *testing.T, fx *leakFixture, c leakCaller) string
}

func leakReaders() []leakReader {
	readers := []leakReader{{
		name: "hook SessionStart",
		run: func(t *testing.T, fx *leakFixture, c leakCaller) string {
			out, errOut := runHook(t, fx.home, c.dir)
			return out + errOut
		},
	}}
	for _, scope := range []string{scopeProject, scopeGlobal, scopeAll} {
		for _, typ := range append([]string{""}, leakLabels...) {
			label := "any"
			if typ != "" {
				label = typ
			}
			readers = append(readers, leakReader{
				name: "recall scope=" + scope + " type=" + label,
				run: func(t *testing.T, fx *leakFixture, c leakCaller) string {
					req := RecallRequest{Query: leakProbe, Limit: maxRecallLimit, Scope: scope, Caller: c.slug(fx.projects)}
					if typ != "" {
						req.Types = []string{typ}
					}
					return mustJSON(t, recallOK(t, fx.mem, req))
				},
			})
		}
	}
	for _, deleted := range []bool{false, true} {
		for _, byCaller := range []bool{false, true} {
			name := "restore scope=all"
			if byCaller {
				name = "restore scope=caller"
			}
			readers = append(readers, leakReader{
				name: fmt.Sprintf("%s deleted=%t", name, deleted),
				run: func(t *testing.T, fx *leakFixture, c leakCaller) string {
					only := ""
					if byCaller {
						only = c.slug(fx.projects)
					}
					into := t.TempDir()
					res := runRestore(t, fx.mem, RestoreOptions{Projects: fx.projects, Into: into, OnlySlug: only, Deleted: deleted})
					return mustJSON(t, res) + "\n" + leakTreeText(t, into)
				},
			})
		}
	}
	readers = append(readers,
		leakReader{
			name:  "migrate dry-run",
			admin: true,
			run: func(t *testing.T, fx *leakFixture, c leakCaller) string {
				res, err := Migrate(context.Background(), fx.mem, SyncOptions{Projects: fx.projects, CentralRoot: fx.mem.Root(), DryRun: true, OnlySlug: c.slug(fx.projects)})
				if err != nil {
					return "error: " + err.Error()
				}
				return mustJSON(t, res)
			},
		},
		leakReader{
			name:  "migrate verify",
			admin: true,
			run: func(t *testing.T, fx *leakFixture, c leakCaller) string {
				res := runMigrate(t, fx.mem, syncOpts(fx.projects, fx.mem))
				if !res.Verified {
					t.Errorf("caller %s, reader migrate verify: Verified = false, mismatches %v", c.name, res.Mismatches)
				}
				return mustJSON(t, res)
			},
		},
	)
	return readers
}

// runLeakMatrix runs every reader for every caller and fails on any canary of a
// protected project the caller does not own.
func runLeakMatrix(t *testing.T, fx *leakFixture) {
	t.Helper()
	runLeakReaders(t, fx, leakReaders())
}

// runLeakReaders is runLeakMatrix over the given readers.
func runLeakReaders(t *testing.T, fx *leakFixture, readers []leakReader) {
	t.Helper()
	for _, r := range readers {
		t.Run(r.name, func(t *testing.T) {
			for _, c := range leakCallers {
				t.Run(c.name, func(t *testing.T) {
					out := r.run(t, fx, c)
					fx.outputs[r.name+"|"+c.name] = out
					assertNoLeak(t, c.name, r.name, out, c.foreign())
					if !r.admin {
						assertNoForeignName(t, c, r.name, out)
					}
				})
			}
		})
	}
}

// proveLeakMatrixLive checks the positive controls, so the matrix cannot pass by
// returning nothing. It reads the outputs the matrix recorded.
func proveLeakMatrixLive(t *testing.T, fx *leakFixture) {
	t.Helper()
	out := func(reader, caller string) string {
		t.Helper()
		v, ok := fx.outputs[reader+"|"+caller]
		if !ok {
			t.Fatalf("no output recorded for reader %s, caller %s", reader, caller)
		}
		return v
	}
	var i1, i2 []string
	for _, label := range leakLabels {
		i1 = append(i1, leakCanary("I1", label))
		i2 = append(i2, leakCanary("I2", label))
	}
	n2Shared := []string{leakCanary("N2", "user"), leakCanary("N2", "feedback")}

	requireCanaries(t, "recall scope=project for I1", out("recall scope=project type=any", "I1"), i1...)
	requireCanaries(t, "recall scope=all for I1", out("recall scope=all type=any", "I1"), i1...)
	requireCanaries(t, "recall scope=project for I2", out("recall scope=project type=any", "I2"), i2...)
	requireCanaries(t, "recall scope=project for N1", out("recall scope=project type=any", "N1"), leakCanary("N1", "project"), leakCanary("N1", "reference"))
	requireCanaries(t, "hook SessionStart for N1", out("hook SessionStart", "N1"), n2Shared...)
	requireCanaries(t, "restore scope=caller deleted=false for I1", out("restore scope=caller deleted=false", "I1"), i1...)
	requireCanaries(t, "restore scope=caller deleted=true for I1", out("restore scope=caller deleted=true", "I1"), leakCanary("I1", leakGone))
	requireCanaries(t, "restore scope=all deleted=true", out("restore scope=all deleted=true", "empty"), leakCanary("N1", leakGone))
	if dry := out("migrate dry-run", "I1"); !strings.Contains(dry, claudecode.Slug(leakIsoOne)) {
		t.Errorf("migrate dry-run for I1 does not name its slug; the inventory is empty")
	}
}

// leakEmbedder is a deterministic stand-in for a provider. Security words and
// time words each count on their own dimension, so a paraphrase of a body with
// no word in common still lands close to it.
type leakEmbedder struct{}

func (leakEmbedder) Identity() embed.Identity {
	return embed.Identity{Provider: "deterministic", Model: "leak-concept-v1", Dims: 3}
}

func (leakEmbedder) Probe(context.Context) error { return nil }

func (leakEmbedder) Embed(_ context.Context, _ embed.TextKind, texts []string) ([][]float32, error) {
	out := make([][]float32, len(texts))
	for i, s := range texts {
		out[i] = leakVector(s)
	}
	return out, nil
}

func leakVector(s string) []float32 {
	v := make([]float32, 3)
	v[2] = 0.3 // shared background, as a real model's anisotropy
	for w := range strings.FieldsSeq(strings.ToLower(s)) {
		switch strings.Trim(w, ".,?") {
		case "secret", "signing", "password", "token", "credential":
			v[0]++
		case "weekly", "daily", "rotates":
			v[1]++
		}
	}
	return v
}

// testLeakVectorArm embeds every row with leakEmbedder, then checks that a
// paraphrase query from each caller never returns a foreign canary. I1's own
// query must find I1's row by meaning, so the dense arm really reached it.
func testLeakVectorArm(t *testing.T) {
	fx := newLeakFixture(t, "signing secret rotates weekly")
	fx.mem.SetProvider(leakEmbedder{}, func(context.Context) (float64, bool) { return 0.5, true })
	const question = "which password token is used for vouching"

	own := mustJSON(t, recallOK(t, fx.mem, RecallRequest{Query: question, Limit: maxRecallLimit, Scope: scopeAll, Caller: leakCallerNamed("I1").slug(fx.projects)}))
	requireCanaries(t, "vector recall for I1", own, leakCanary("I1", "project"))
	id := DocID(claudecode.Slug(leakIsoOne), leakFileName(leakCanary("I1", "project")))
	if n := vectorCount(t, fx.mem, id); n == 0 {
		t.Fatal("I1 row has no vector after I1's own recall: the dense arm did not reach the isolated bank")
	}

	for _, c := range leakCallers {
		out := mustJSON(t, recallOK(t, fx.mem, RecallRequest{Query: question, Limit: maxRecallLimit, Scope: scopeAll, Caller: c.slug(fx.projects)}))
		assertNoLeak(t, c.name, "vector recall scope=all", out, c.foreign())
		if c.name == "N1" {
			requireCanaries(t, "vector recall for N1", out, leakCanary("N1", "project"))
		}
	}
}

// testLeakSticky removes the isolate line after the isolated rows are stored.
// The rows stay in their isolated banks and no reader sees them.
func testLeakSticky(t *testing.T) {
	fx := newLeakFixture(t, leakExtra)
	setExcludeFile(t, leakExcluded+"\n")
	runSync(t, fx.mem, syncOpts(fx.projects, fx.mem))
	assertLeakDisk(t, fx)
	runLeakMatrix(t, fx)
}

// testLeakExclusionOverride switches I2 from its isolate line to a plain exclude
// line. The next sync purges I2 from every bank, the archives and the index.
func testLeakExclusionOverride(t *testing.T) {
	fx := newLeakFixture(t, leakExtra)
	iso2 := claudecode.Slug(leakIsoTwo)
	var ids []string
	for _, label := range leakLabels {
		ids = append(ids, DocID(iso2, leakFileName(leakCanary("I2", label))))
	}
	for _, id := range ids {
		seedVector(t, fx.mem, id)
	}
	before := leakBankTexts(t, fx.mem.Root())
	requireCanaries(t, "before the override, isolated bank of I2", before[IsolatedBank(iso2)], leakCanary("I2", "user"), leakCanary("I2", "reference"))
	requireCanaries(t, "before the override, isolated archive", before[IsolatedArchiveBank], leakCanary("I2", leakGone))

	setExcludeFile(t, "isolate "+leakRoot+"\n"+leakIsoTwo+"\n"+leakExcluded+"\n")
	runSync(t, fx.mem, syncOpts(fx.projects, fx.mem))

	for name, text := range leakBankTexts(t, fx.mem.Root()) {
		for _, c := range leakedCanaries(text, []string{"I2"}) {
			t.Errorf("exclusion override: bank file %s still holds canary %s", name, c)
		}
	}
	for _, c := range leakedCanaries(leakIndexText(t, fx.mem), []string{"I2"}) {
		t.Errorf("exclusion override: the full-text index still holds canary %s", c)
	}
	for _, id := range ids {
		if n := vectorCount(t, fx.mem, id); n != 0 {
			t.Errorf("exclusion override: vectors for row %s = %d, want 0", id, n)
		}
	}
}

// seedLeakStaleRow stores one row of project slug straight into bank, as a stale
// isolated row sits in a shared bank. Its body holds the matrix probe, so every
// reader's query reaches it. The metadata matches a synced row of that project.
func seedLeakStaleRow(t *testing.T, mem *memory.Memory, bank, slug, canary string) {
	t.Helper()
	file := leakFileName(canary)
	id := DocID(slug, file)
	entry := memory.Entry{
		ID:        id,
		Content:   leakProbe + " " + leakExtra + " " + canary,
		Source:    claudeCodeSource,
		Timestamp: 1,
		Metadata: map[string]any{
			"document_id": id,
			"project":     slug,
			"file":        file,
			"name":        canary,
			"description": "leak matrix stale row",
			"kind":        "feedback",
		},
	}
	if err := mem.RetainRaw(context.Background(), bank, []memory.Entry{entry}); err != nil {
		t.Fatal(err)
	}
}

// testLeakStaleIsolatedRows seeds one stale row of I1 and one of I2 straight into
// cc-global. A sync deletes an undesired cc- row of a project whose directory it
// saw, so the stale rows would not survive the hook's own sync. The directories of
// I1 and I2 are removed first: sync then withholds those rows instead of deleting
// them, as it does for any project whose memory directory is gone. Every caller
// except the owner must miss a row, and the owner may see its own under the scopes
// that read cc-global. The SessionStart hook must miss both rows for every caller.
func testLeakStaleIsolatedRows(t *testing.T) {
	fx := newLeakFixture(t, leakExtra)
	for _, dir := range []string{leakIsoOne, leakIsoTwo} {
		if err := os.RemoveAll(filepath.Join(fx.projects, claudecode.Slug(dir))); err != nil {
			t.Fatal(err)
		}
	}
	staleI1 := leakCanary("I1", "stale")
	staleI2 := leakCanary("I2", "stale")
	seedLeakStaleRow(t, fx.mem, GlobalBank, claudecode.Slug(leakIsoOne), staleI1)
	seedLeakStaleRow(t, fx.mem, GlobalBank, claudecode.Slug(leakIsoTwo), staleI2)

	// migrate verify compares the banks with the memory directories, which this
	// subtest removed, so it reports the isolated rows as extra. Every other reader
	// runs as in the matrix.
	readers := slices.DeleteFunc(leakReaders(), func(r leakReader) bool { return r.name == "migrate verify" })
	runLeakReaders(t, fx, readers)

	for _, c := range leakCallers {
		out := fx.outputs["hook SessionStart|"+c.name]
		for _, canary := range []string{staleI1, staleI2} {
			if strings.Contains(out, canary) {
				t.Errorf("caller %s, reader hook SessionStart: canary %s of an isolated project was injected", c.name, canary)
			}
		}
	}
	// Positive control: I1 keeps its own stale row under global, so the seed is read.
	requireCanaries(t, "recall scope=global for I1", fx.outputs["recall scope=global type=any|I1"], staleI1)
}

// testLeakStickyAfterEmpty empties the isolated bank of I1 and then stores a new
// I1 memory. The isolate line is gone by then, so I1 stays isolated only through
// the durable registry. The reborn row must sit in I1's isolated bank and reach no
// other bank, and no reader of the matrix may show it to a caller that is not I1.
func testLeakStickyAfterEmpty(t *testing.T) {
	fx := newLeakFixture(t, leakExtra)
	i1 := claudecode.Slug(leakIsoOne)
	setExcludeFile(t, leakExcluded+"\n")

	// Delete every I1 memory file. The memory directory stays, so the sync sees I1
	// with no memories and empties its bank rather than withholding the deletes.
	memDir := filepath.Join(fx.projects, i1, "memory")
	entries, err := os.ReadDir(memDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if !e.IsDir() {
			if err := os.Remove(filepath.Join(memDir, e.Name())); err != nil {
				t.Fatal(err)
			}
		}
	}
	if res := runSync(t, fx.mem, syncOpts(fx.projects, fx.mem)); res.DeletesWithheld {
		t.Fatal("sync withheld the deletes of I1; the isolated bank did not empty")
	}
	if text := leakBankTexts(t, fx.mem.Root())[IsolatedBank(i1)]; strings.Contains(text, "CANARY-I1-") {
		t.Errorf("isolated bank of I1 still holds I1 rows after its memories were deleted")
	}

	reborn := leakCanary("I1", "reborn")
	writeLeakNote(t, fx.projects, leakProjectNamed("I1"), "reborn", "project", leakExtra)
	runSync(t, fx.mem, syncOpts(fx.projects, fx.mem))

	banks := leakBankTexts(t, fx.mem.Root())
	requireCanaries(t, "disk: isolated bank of I1 after the reborn memory", banks[IsolatedBank(i1)], reborn)
	for name, text := range banks {
		if name != IsolatedBank(i1) && strings.Contains(text, reborn) {
			t.Errorf("disk: bank file %s holds the reborn canary %s; it must live only in the isolated bank of I1", name, reborn)
		}
	}

	runLeakMatrix(t, fx)
	requireCanaries(t, "recall scope=project for I1 after the reborn memory", fx.outputs["recall scope=project type=any|I1"], reborn)
}

// TestIsolationLeakMatrix runs the leak matrix: five projects, every memory kind,
// one canary per file. Every reader is run for every caller. Each subtest builds
// its own fixture where it changes the exclude list, the vectors or the banks.
func TestIsolationLeakMatrix(t *testing.T) {
	fx := newLeakFixture(t, leakExtra)
	t.Run("disk", func(t *testing.T) { assertLeakDisk(t, fx) })
	t.Run("matrix", func(t *testing.T) { runLeakMatrix(t, fx) })
	t.Run("proof of life", func(t *testing.T) { proveLeakMatrixLive(t, fx) })
	t.Run("vector arm", testLeakVectorArm)
	t.Run("sticky", testLeakSticky)
	t.Run("exclusion override", testLeakExclusionOverride)
	t.Run("stale isolated rows", testLeakStaleIsolatedRows)
	t.Run("sticky after the bank empties", testLeakStickyAfterEmpty)
}
