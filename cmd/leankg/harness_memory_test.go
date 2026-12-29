package main

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// harnessBanks is the content of every harness bank and its manifest under root.
func harnessBanks(t *testing.T, root string) map[string]string {
	t.Helper()
	out := snapshotTree(t, root)
	maps.DeleteFunc(out, func(path, _ string) bool {
		return !strings.Contains(path, "cci-h-") && !strings.HasPrefix(path, "harness"+string(filepath.Separator))
	})
	return out
}

// The harness index shares the memory root, its bank lock and its search index
// with agent memory. Memory maintenance and writes leave its banks alone, its
// search folds text as memory search does, and the two can run at once.
func TestHarnessBanksSurviveMemoryMaintenanceAndWrites(t *testing.T) {
	cliBinary(t)
	home, project := harnessVerbEnv(t)
	root := filepath.Join(home, ".leankg", "memory")
	projects := filepath.Join(home, ".claude", "projects")
	seedMemoryFixture(t, projects)
	if err := os.WriteFile(filepath.Join(project, "CLAUDE.md"), []byte("Kiểm tra đường dẫn trước khi ghi.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) string {
		t.Helper()
		stdout, stderr, code := runCLIIn(t, project, args...)
		if code != 0 {
			t.Fatalf("%v: exit %d\n%s\n%s", args, code, stdout, stderr)
		}
		return stdout
	}
	run("harness", "sync")
	before := harnessBanks(t, root)
	if len(before) == 0 {
		t.Fatal("harness sync wrote no bank")
	}

	run("memory", "sync")
	run("memory", "remember", "deploy-window", "--type", "project", "Deploys", "stop", "Friday")
	run("memory", "supersede", "deploy-window", "deploy-window-2", "Deploys", "stop", "Thursday")
	run("memory", "forget", "deploy-window-2")
	if _, _, code := runCLIIn(t, project, "memory", "forget", "release"); code == 0 {
		t.Error("forget accepted the name of a harness row")
	}
	run("memory", "sync", "--rebuild")
	run("memory", "migrate")
	restored := filepath.Join(t.TempDir(), "restored")
	run("memory", "restore", "--into", restored, "--deleted")
	for path, body := range snapshotTree(t, restored) {
		if strings.Contains(body, "Cut a release.") || strings.Contains(path, "cci-h") {
			t.Errorf("restore wrote a harness row: %s", path)
		}
	}
	if after := harnessBanks(t, root); !maps.Equal(before, after) {
		t.Errorf("memory commands changed the harness banks:\nbefore %v\nafter %v", before, after)
	}
	if out := run("harness", "search", "duong", "dan"); !strings.Contains(out, "CLAUDE") {
		t.Errorf("search without diacritics did not find the file:\n%s", out)
	}

	// The session hook's memory sync and harness refresh, and a harness sync, all
	// writing banks at once. A lock cycle would hang the test.
	var wg sync.WaitGroup
	for i, args := range [][]string{{"harness", "sync"}, {"memory", "sync", "--rebuild"}, {"memory", "hook"}, {"memory", "remember", "parallel-note", "--type", "project", "one"}} {
		path := filepath.Join(project, ".claude", "rules", "r"+string(rune('a'+i))+".md")
		if err := os.WriteFile(path, []byte("rule added during the run\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			stdout, stderr, code := runCLIIn(t, project, args...)
			// A sync that finds the lock held says so and is not a failure here.
			if code != 0 && !strings.Contains(stderr, "lock") {
				t.Errorf("%v: exit %d\n%s\n%s", args, code, stdout, stderr)
			}
		}()
	}
	wg.Wait()
	run("harness", "sync")
	out := run("harness", "list", "--kind", "rule")
	for _, name := range []string{"ra.md", "rb.md", "rc.md", "rd.md"} {
		if !strings.Contains(out, name) {
			t.Errorf("rule %s added during the run is not listed:\n%s", name, out)
		}
	}
}

// The user keeps one deny-list, under the central memory root. LEANKG_HOME moves
// the harness banks but not that list, so they are still masked by it.
func TestHarnessSyncMasksWithTheCentralDenyListUnderLeanKGHome(t *testing.T) {
	home, project := harnessVerbEnv(t)
	moved := t.TempDir()
	t.Setenv("LEANKG_HOME", moved)
	central := filepath.Join(home, ".leankg", "memory")
	if err := os.MkdirAll(central, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(central, "scrub.txt"), []byte("zzdeniedword\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "CLAUDE.md"), []byte("the zzdeniedword note\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, out := runHarness(t, "sync"); code != 0 {
		t.Fatalf("sync: %s", out)
	}
	banks := harnessBanks(t, filepath.Join(moved, "memory"))
	if len(banks) == 0 {
		t.Fatal("harness sync wrote no bank under LEANKG_HOME")
	}
	for path, body := range banks {
		if strings.Contains(body, "zzdeniedword") {
			t.Errorf("%s holds a denied word", path)
		}
	}
	code, out := runHarness(t, "search", "note")
	if code != 0 || !strings.Contains(out, "CLAUDE") || strings.Contains(out, "zzdeniedword") {
		t.Errorf("search: exit %d: %s", code, out)
	}
}
