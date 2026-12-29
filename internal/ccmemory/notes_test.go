package ccmemory

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/FreePeak/LeanKG/internal/flock"
	"github.com/FreePeak/LeanKG/internal/memory"
	"github.com/FreePeak/LeanKG/internal/sessionlink/claudecode"
)

// noteSetup is a synced central memory over the shared Claude fixture, and the
// directory of a repository the notes are written from.
func noteSetup(t *testing.T) (projects string, mem *memory.Memory, cwd string) {
	t.Helper()
	projects, mem = applySetup(t)
	runSync(t, mem, syncOpts(projects, mem))
	return projects, mem, filepath.Join(t.TempDir(), "note-repo")
}

func remember(t *testing.T, mem *memory.Memory, req NoteRequest) NoteResult {
	t.Helper()
	res, err := Remember(context.Background(), mem, req)
	if err != nil {
		t.Fatalf("Remember(%+v): %v", req, err)
	}
	return res
}

// names returns the names recall gives the caller in cwd for query, over every
// central bank.
func names(t *testing.T, mem *memory.Memory, cwd, query string) map[string]RecalledMemory {
	t.Helper()
	caller := ""
	if cwd != "" {
		caller = claudecode.Slug(cwd)
	}
	res := recallOK(t, mem, RecallRequest{Query: query, Scope: "all", Caller: caller, Limit: 50})
	out := map[string]RecalledMemory{}
	for _, m := range res.Memories {
		out[m.Name] = m
	}
	return out
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// dropDerived deletes the banks and the index, and opens the root again.
func dropDerived(t *testing.T, mem *memory.Memory) *memory.Memory {
	t.Helper()
	root := mem.Root()
	for _, p := range []string{"banks", "index.db", "index.db-wal", "index.db-shm"} {
		if err := os.RemoveAll(filepath.Join(root, p)); err != nil {
			t.Fatal(err)
		}
	}
	again, err := memory.Open(context.Background(), filepath.Dir(filepath.Dir(root)), false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = again.Close() })
	return again
}

func TestRememberWritesAFileAndRecallSeesIt(t *testing.T) {
	projects, mem, cwd := noteSetup(t)

	res := remember(t, mem, NoteRequest{Projects: projects, Cwd: cwd, Name: "review-order", Type: "user",
		Description: "Order findings by severity", Content: "Review findings are listed by severity."})

	if res.Scope != "global" || res.Bank != GlobalBank || res.ID == "" {
		t.Fatalf("result = %+v, want scope global in cc-global with an id", res)
	}
	want := filepath.Join(mem.Root(), "notes", "global", "review-order.md")
	if res.File != want {
		t.Errorf("file = %q, want %q", res.File, want)
	}
	text := readFile(t, want)
	for _, part := range []string{"name: review-order", "description: Order findings by severity", "metadata:\n  type: user", "Review findings are listed by severity."} {
		if !strings.Contains(text, part) {
			t.Errorf("file lacks %q:\n%s", part, text)
		}
	}
	index := readFile(t, filepath.Join(mem.Root(), "notes", "global", "MEMORY.md"))
	if index != "- [review-order](review-order.md) - Order findings by severity\n" {
		t.Errorf("index = %q", index)
	}
	got, ok := names(t, mem, "", "severity")["review-order"]
	if !ok || got.ID != res.ID || got.Kind != "user" || got.Description != "Order findings by severity" {
		t.Fatalf("recalled = %+v (found %v)", got, ok)
	}
}

func TestRememberUpdatesInPlace(t *testing.T) {
	projects, mem, cwd := noteSetup(t)
	req := NoteRequest{Projects: projects, Cwd: cwd, Name: "build-rule", Type: "project", Content: "Build with make alpha."}
	first := remember(t, mem, req)
	req.Content = "Build with make bravo."
	second := remember(t, mem, req)

	if first.ID != second.ID || second.Scope != "project" || second.Bank != ProjectBank(claudecode.Slug(cwd)) {
		t.Fatalf("first = %+v, second = %+v; want the same id in the project bank", first, second)
	}
	rows := bankRows(t, mem, second.Bank)
	if len(rows) != 1 || !strings.Contains(rows[second.ID].Content, "bravo") {
		t.Fatalf("rows = %+v, want one updated row", rows)
	}
}

func TestSyncRebuildsNotesFromFiles(t *testing.T) {
	projects, mem, cwd := noteSetup(t)
	g := remember(t, mem, NoteRequest{Projects: projects, Cwd: cwd, Name: "global-fact", Type: "feedback", Content: "kumquat global."})
	p := remember(t, mem, NoteRequest{Projects: projects, Cwd: cwd, Name: "local-fact", Type: "reference", Content: "kumquat local."})

	mem = dropDerived(t, mem)
	res := runSync(t, mem, syncOpts(projects, mem))

	if res.Documents != 8 {
		t.Errorf("documents = %d, want 6 Claude files and 2 notes", res.Documents)
	}
	got := names(t, mem, cwd, "kumquat")
	if got["global-fact"].ID != g.ID || got["local-fact"].ID != p.ID {
		t.Fatalf("recalled after rebuild = %+v", got)
	}
}

func TestSyncKeepsNotesAndClaudeRowsApart(t *testing.T) {
	projects, mem, cwd := noteSetup(t)
	before := len(bankRows(t, mem, GlobalBank))
	g := remember(t, mem, NoteRequest{Projects: projects, Cwd: cwd, Name: "kept", Type: "user", Content: "kumquat."})

	for _, opts := range []SyncOptions{
		syncOpts(projects, mem),
		{Projects: projects, CentralRoot: mem.Root(), Rebuild: true},
		// A missing projects root must not remove Claude rows just because
		// the notes make the desired set non-empty.
		{Projects: filepath.Join(t.TempDir(), "absent"), CentralRoot: mem.Root()},
		{Projects: projects, CentralRoot: mem.Root(), OnlySlug: "-work-alpha"},
	} {
		runSync(t, mem, opts)
		rows := bankRows(t, mem, GlobalBank)
		if len(rows) != before+1 || rows[g.ID].ID == "" {
			t.Fatalf("after %+v: %d global rows, want %d with the note", opts, len(rows), before+1)
		}
	}
	if n := len(bankRows(t, mem, ArchiveBank)); n != 0 {
		t.Errorf("archive rows = %d, want 0", n)
	}
}

func TestForgetRemovesTheFileAndArchivesTheRow(t *testing.T) {
	projects, mem, cwd := noteSetup(t)
	res := remember(t, mem, NoteRequest{Projects: projects, Cwd: cwd, Name: "obsolete", Type: "project", Content: "kumquat."})

	out, err := Forget(context.Background(), mem, NoteRequest{Projects: projects, Cwd: cwd, Name: "obsolete"})
	if err != nil {
		t.Fatal(err)
	}

	if out.ID != res.ID {
		t.Errorf("forgot %q, want %q", out.ID, res.ID)
	}
	if _, err := os.Stat(res.File); !os.IsNotExist(err) {
		t.Errorf("file still there: %v", err)
	}
	if got := readFile(t, filepath.Join(filepath.Dir(res.File), "MEMORY.md")); got != "" {
		t.Errorf("index = %q, want empty", got)
	}
	if len(bankRows(t, mem, res.Bank)) != 0 {
		t.Error("row still in its bank")
	}
	archived := bankRows(t, mem, ArchiveBank)[res.ID]
	if archived.Metadata["deleted_at"] == nil {
		t.Fatalf("no archive copy: %+v", archived)
	}
	if _, err := Forget(context.Background(), mem, NoteRequest{Projects: projects, Cwd: cwd, Name: "obsolete"}); err == nil {
		t.Error("forgetting a missing memory: want an error")
	}
}

func TestSupersedeRetiresTheOldNote(t *testing.T) {
	projects, mem, cwd := noteSetup(t)
	old := remember(t, mem, NoteRequest{Projects: projects, Cwd: cwd, Name: "old-port", Type: "user", Content: "kumquat port one."})

	res, err := Supersede(context.Background(), mem, NoteRequest{Projects: projects, Cwd: cwd, Old: "old-port", Name: "new-port", Content: "kumquat port two."})
	if err != nil {
		t.Fatal(err)
	}

	if res.Superseded != old.ID || res.Type != "user" || res.Scope != "global" {
		t.Errorf("result = %+v, want superseded %s with the old type and scope", res, old.ID)
	}
	got := names(t, mem, "", "kumquat")
	if _, ok := got["old-port"]; ok || got["new-port"].ID != res.ID {
		t.Fatalf("recall = %+v, want new only", got)
	}
	if !strings.Contains(readFile(t, old.File), "superseded_by: "+res.ID) {
		t.Error("old file lacks the superseded_by link")
	}
	if got := bankRows(t, mem, ArchiveBank)[old.ID].Metadata["superseded_by"]; got != res.ID {
		t.Errorf("archive superseded_by = %v, want %s", got, res.ID)
	}
	if strings.Contains(readFile(t, filepath.Join(filepath.Dir(old.File), "MEMORY.md")), "old-port") {
		t.Error("index still lists the retired note")
	}
	block, err := hookBlock(context.Background(), mem, HookOptions{Home: t.TempDir(), CallerDir: cwd}, excludeList{})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(block, "old-port") || !strings.Contains(block, "new-port") {
		t.Errorf("session block = %q", block)
	}
	// A retired name is not silently overwritten.
	if _, err := Remember(context.Background(), mem, NoteRequest{Projects: projects, Cwd: cwd, Name: "old-port", Type: "user", Content: "again"}); err == nil {
		t.Error("remember over a retired note: want an error")
	}
}

func TestSupersedeSurvivesInterruption(t *testing.T) {
	for _, step := range []string{stepNewWritten, stepOldRetired} {
		t.Run(step, func(t *testing.T) {
			projects, mem, cwd := noteSetup(t)
			old := remember(t, mem, NoteRequest{Projects: projects, Cwd: cwd, Name: "first", Type: "user", Content: "kumquat one."})
			stop := errors.New("interrupted")
			noteStep = func(s string) error {
				if s == step {
					return stop
				}
				return nil
			}
			t.Cleanup(func() { noteStep = nil })
			req := NoteRequest{Projects: projects, Cwd: cwd, Old: "first", Name: "second", Content: "kumquat two."}

			if _, err := Supersede(context.Background(), mem, req); !errors.Is(err, stop) {
				t.Fatalf("err = %v, want the interruption", err)
			}
			if got := names(t, mem, "", "kumquat"); got["first"].ID != old.ID {
				t.Fatalf("old fact gone after interruption: %+v", got)
			}
			if _, err := os.Stat(filepath.Join(filepath.Dir(old.File), "second.md")); err != nil {
				t.Fatalf("new fact not on disk: %v", err)
			}

			noteStep = nil
			if step == stepNewWritten {
				if _, err := Supersede(context.Background(), mem, req); err != nil {
					t.Fatalf("repeat: %v", err)
				}
			} else {
				runSync(t, mem, syncOpts(projects, mem))
			}
			got := names(t, mem, "", "kumquat")
			if _, ok := got["first"]; ok || got["second"].ID == "" {
				t.Fatalf("after recovery = %+v", got)
			}
		})
	}
}

func TestSupersedeAndForgetHideAClaudeMemoryUntilItChanges(t *testing.T) {
	for _, verb := range []string{"supersede", "forget"} {
		t.Run(verb, func(t *testing.T) {
			projects, mem, cwd := noteSetup(t)
			file := memFile(projects, "-work-alpha", "prefer-tabs.md")
			var res NoteResult
			var err error
			if verb == "supersede" {
				res, err = Supersede(context.Background(), mem, NoteRequest{Projects: projects, Cwd: cwd, Old: "Prefer tabs", Name: "prefer-spaces", Content: "Use spaces."})
			} else {
				res, err = Forget(context.Background(), mem, NoteRequest{Projects: projects, Cwd: cwd, Name: "Prefer tabs"})
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(res.EditFiles) != 1 || res.EditFiles[0] != file {
				t.Errorf("edit_files = %v, want %s", res.EditFiles, file)
			}
			if _, ok := names(t, mem, "", "tabs indentation")["Prefer tabs"]; ok {
				t.Fatal("hidden memory still recalled")
			}
			block, err := hookBlock(context.Background(), mem, HookOptions{Home: t.TempDir(), CallerDir: cwd}, excludeList{})
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(block, "Prefer tabs") {
				t.Errorf("session block shows the hidden memory: %q", block)
			}
			// The marker outlives the derived files.
			mem = dropDerived(t, mem)
			runSync(t, mem, syncOpts(projects, mem))
			if _, ok := names(t, mem, "", "tabs indentation")["Prefer tabs"]; ok {
				t.Fatal("hidden memory recalled after a rebuild")
			}
			writeFile(t, file, strings.Replace(readFile(t, file), "Use tabs.", "Use tabs, always.", 1))
			runSync(t, mem, syncOpts(projects, mem))
			if _, ok := names(t, mem, "", "tabs indentation")["Prefer tabs"]; !ok {
				t.Fatal("changed memory still hidden")
			}
		})
	}
}

func TestMigrateVerifiesWithNotes(t *testing.T) {
	projects, mem, cwd := noteSetup(t)
	remember(t, mem, NoteRequest{Projects: projects, Cwd: cwd, Name: "counted", Type: "user", Content: "kumquat"})

	res, err := Migrate(context.Background(), mem, syncOpts(projects, mem))
	if err != nil {
		t.Fatal(err)
	}
	if !res.Verified || res.Documents != 7 {
		t.Fatalf("migrate = %+v, want verified with 7 documents", res)
	}
}

func TestRememberHonoursExcludeAndIsolate(t *testing.T) {
	projects, mem, cwd := noteSetup(t)
	list := filepath.Join(t.TempDir(), "exclude")
	t.Setenv(excludeFileEnv, list)

	writeFile(t, list, cwd+"\n")
	_, err := Remember(context.Background(), mem, NoteRequest{Projects: projects, Cwd: cwd, Name: "no", Type: "user", Content: "kumquat"})
	if err == nil || !strings.Contains(err.Error(), "exclude") {
		t.Fatalf("excluded project: err = %v", err)
	}
	if _, err := os.Stat(filepath.Join(mem.Root(), "notes")); !os.IsNotExist(err) {
		t.Errorf("excluded project wrote under notes: %v", err)
	}

	writeFile(t, list, "")
	shared := remember(t, mem, NoteRequest{Projects: projects, Cwd: cwd, Name: "shared", Type: "user", Content: "mango"})
	writeFile(t, list, "isolate "+cwd+"\n")
	if _, err := Supersede(context.Background(), mem, NoteRequest{Projects: projects, Cwd: cwd, Old: shared.ID, Name: "private", Content: "mango two"}); err == nil {
		t.Error("an isolated project superseded a global memory")
	}
	res := remember(t, mem, NoteRequest{Projects: projects, Cwd: cwd, Name: "secret", Type: "user", Content: "kumquat"})
	if res.Bank != IsolatedBank(claudecode.Slug(cwd)) || res.Scope != "project" {
		t.Fatalf("isolated result = %+v", res)
	}
	if _, ok := bankRows(t, mem, GlobalBank)[res.ID]; ok {
		t.Error("isolated note reached cc-global")
	}
	other := filepath.Join(t.TempDir(), "other-repo")
	if got := names(t, mem, other, "kumquat"); len(got) != 0 {
		t.Errorf("another repository sees %+v", got)
	}
	if got := names(t, mem, cwd, "kumquat"); got["secret"].ID != res.ID {
		t.Errorf("owner sees %+v", got)
	}
}

func TestRememberScrubsBeforeTheFileIsWritten(t *testing.T) {
	projects, mem, cwd := noteSetup(t)
	writeFile(t, filepath.Join(mem.Root(), scrubFile), "zebra-[0-9]+\n")

	res := remember(t, mem, NoteRequest{Projects: projects, Cwd: cwd, Name: "masked", Type: "user",
		Description: "about zebra-42", Content: "token zebra-42 and password=hunter2secret"})

	text := readFile(t, res.File)
	if strings.Contains(text, "zebra-42") || strings.Contains(text, "hunter2secret") || !strings.Contains(text, "[SCRUBBED]") {
		t.Fatalf("file not masked:\n%s", text)
	}
}

func TestRememberValidates(t *testing.T) {
	projects, mem, cwd := noteSetup(t)
	ok := NoteRequest{Projects: projects, Cwd: cwd, Name: "fine", Type: "user", Content: "body"}
	with := func(f func(*NoteRequest)) NoteRequest { r := ok; f(&r); return r }
	cases := map[string]NoteRequest{
		"traversal":    with(func(r *NoteRequest) { r.Name = "../x" }),
		"separator":    with(func(r *NoteRequest) { r.Name = "a/b" }),
		"index name":   with(func(r *NoteRequest) { r.Name = "memory" }),
		"upper case":   with(func(r *NoteRequest) { r.Name = "Fine" }),
		"empty name":   with(func(r *NoteRequest) { r.Name = "" }),
		"long name":    with(func(r *NoteRequest) { r.Name = strings.Repeat("a", 81) }),
		"no content":   with(func(r *NoteRequest) { r.Content = " \n" }),
		"no type":      with(func(r *NoteRequest) { r.Type = "" }),
		"bad scope":    with(func(r *NoteRequest) { r.Scope = "team" }),
		"too big":      with(func(r *NoteRequest) { r.Content = strings.Repeat("x", maxDocBytes) }),
		"bad utf8":     with(func(r *NoteRequest) { r.Content = "a\xffb" }),
		"long summary": with(func(r *NoteRequest) { r.Description = strings.Repeat("d", 600) }),
		"no cwd":       with(func(r *NoteRequest) { r.Cwd, r.Type = "", "project" }),
	}
	for name, req := range cases {
		if _, err := Remember(context.Background(), mem, req); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
	if _, err := os.Stat(filepath.Join(mem.Root(), "notes")); !os.IsNotExist(err) {
		t.Errorf("a refused write created notes: %v", err)
	}

	res := remember(t, mem, with(func(r *NoteRequest) {
		r.Description, r.Content = "one\ntwo\x1b", "line\r\nnext\x00\x1b[31m"
	}))
	text := readFile(t, res.File)
	if !strings.Contains(text, "description: one two\n") || strings.ContainsAny(text, "\x00\x1b\r") {
		t.Errorf("control characters not handled: %q", text)
	}
}

func TestRememberRefusesASymlinkEscape(t *testing.T) {
	projects, mem, cwd := noteSetup(t)
	outside := t.TempDir()
	if err := os.MkdirAll(filepath.Join(mem.Root(), "notes"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(mem.Root(), "notes", "global")); err != nil {
		t.Fatal(err)
	}
	_, err := Remember(context.Background(), mem, NoteRequest{Projects: projects, Cwd: cwd, Name: "out", Type: "user", Content: "body"})
	if err == nil {
		t.Fatal("want a refusal")
	}
	if entries, _ := os.ReadDir(outside); len(entries) != 0 {
		t.Errorf("wrote outside: %v", entries)
	}
}

func TestRememberReturnsSimilarMemories(t *testing.T) {
	projects, mem, cwd := noteSetup(t)
	for i := range 5 {
		remember(t, mem, NoteRequest{Projects: projects, Cwd: cwd, Name: fmt.Sprintf("kumquat-%d", i), Type: "user", Content: fmt.Sprintf("kumquat %d", i)})
	}
	res := remember(t, mem, NoteRequest{Projects: projects, Cwd: cwd, Name: "kumquat-new", Type: "user", Content: "kumquat again"})
	if len(res.Similar) != 3 {
		t.Fatalf("similar = %+v, want 3", res.Similar)
	}
	for _, s := range res.Similar {
		if s.ID == res.ID || s.Name == "" {
			t.Errorf("similar row = %+v", s)
		}
	}
}

func TestConcurrentRememberLosesNothing(t *testing.T) {
	projects, mem, cwd := noteSetup(t)
	home := filepath.Dir(filepath.Dir(mem.Root()))
	const n = 8
	var wg sync.WaitGroup
	for i := range n {
		// A separate handle each, as two processes would have.
		h, err := memory.Open(context.Background(), home, false)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = h.Close() })
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := Remember(context.Background(), h, NoteRequest{Projects: projects, Cwd: cwd,
				Name: fmt.Sprintf("writer-%d", i), Type: "user", Content: fmt.Sprintf("kumquat %d", i)}); err != nil {
				t.Error(err)
			}
			if i%3 == 0 {
				if _, err := Sync(context.Background(), h, SyncOptions{Projects: projects, CentralRoot: h.Root(), WaitForLock: true}); err != nil {
					t.Error(err)
				}
			}
		}()
	}
	wg.Wait()
	got := names(t, mem, "", "kumquat")
	index := readFile(t, filepath.Join(mem.Root(), "notes", "global", "MEMORY.md"))
	for i := range n {
		name := fmt.Sprintf("writer-%d", i)
		if got[name].ID == "" || !strings.Contains(index, name) {
			t.Errorf("%s lost", name)
		}
	}
}

func TestRememberWaitsForTheLockWithABound(t *testing.T) {
	projects, mem, cwd := noteSetup(t)
	release, err := flock.Lock(filepath.Join(mem.Root(), syncLockFile))
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	old := noteLockWait
	noteLockWait = 0
	t.Cleanup(func() { noteLockWait = old })

	_, err = Remember(context.Background(), mem, NoteRequest{Projects: projects, Cwd: cwd, Name: "busy", Type: "user", Content: "x"})
	if !errors.Is(err, ErrLockHeld) || !strings.Contains(err.Error(), "retry") {
		t.Fatalf("err = %v, want a retryable lock error", err)
	}
}

func TestRestoreWritesNoteRowsUnderNotes(t *testing.T) {
	projects, mem, cwd := noteSetup(t)
	remember(t, mem, NoteRequest{Projects: projects, Cwd: cwd, Name: "restorable", Type: "user", Content: "kumquat"})
	into := t.TempDir()

	res, err := Restore(context.Background(), mem, RestoreOptions{Projects: projects, Into: into})
	if err != nil {
		t.Fatal(err)
	}
	if res.Written != 7 {
		t.Errorf("written = %d, want 7", res.Written)
	}
	if !strings.Contains(readFile(t, filepath.Join(into, "notes", "global", "restorable.md")), "kumquat") {
		t.Error("note not restored")
	}
}

func TestForgetHonoursExcludeAndIsolate(t *testing.T) {
	projects, mem, cwd := noteSetup(t)
	list := filepath.Join(t.TempDir(), "exclude")
	t.Setenv(excludeFileEnv, list)
	writeFile(t, list, "")
	shared := remember(t, mem, NoteRequest{Projects: projects, Cwd: cwd, Name: "shared", Type: "user", Content: "mango"})

	for content, want := range map[string]string{cwd + "\n": "exclude", "isolate " + cwd + "\n": "isolated"} {
		writeFile(t, list, content)
		_, err := Forget(context.Background(), mem, NoteRequest{Projects: projects, Cwd: cwd, ID: shared.ID})
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("forget with %q listed: %v", want, err)
		}
	}
	writeFile(t, list, "")
	if got := names(t, mem, cwd, "mango"); got["shared"].ID != shared.ID {
		t.Fatalf("the global memory is gone: %+v", got)
	}
	writeFile(t, list, "isolate "+cwd+"\n")
	own := remember(t, mem, NoteRequest{Projects: projects, Cwd: cwd, Name: "secret", Type: "user", Content: "kumquat"})
	if _, err := Forget(context.Background(), mem, NoteRequest{Projects: projects, Cwd: cwd, ID: own.ID}); err != nil {
		t.Errorf("an isolated project forgetting its own memory: %v", err)
	}
}
