package dashboard

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/gitobj/gittest"
)

type repoCheck struct {
	Path    string `json:"path"`
	Refusal string `json:"refusal"`
	PartOf  string `json:"part_of"`
	Holds   string `json:"holds"`
	Repos   []struct {
		Path    string `json:"path"`
		Files   int    `json:"files"`
		Indexed bool   `json:"indexed"`
		PartOf  string `json:"part_of"`
	} `json:"repos"`
}

// repoSetup adds suite, which holds amber, birch and cedar; amber was indexed
// earlier, through recorded, another path of it.
func repoSetup(t *testing.T, recorded func(suite string) string) (indexFixture, string) {
	t.Helper()
	gittest.SkipWithoutGit(t)
	codes := map[string]stateCode{}
	var served []string
	f := indexSetup(t, func(o *Options) {
		before := o.Dirs
		o.Dirs = func() []string { return append(before(), served...) }
		probe := o.Probe
		o.Probe = func() (func(context.Context, string) bool, func()) {
			has, done := probe()
			return func(ctx context.Context, dir string) bool { return codes[dir].elements > 0 || has(ctx, dir) }, done
		}
	})
	suite := filepath.Join(f.home, "suite")
	for _, name := range []string{"amber", "birch", "cedar"} {
		dir := filepath.Join(suite, name)
		gittest.WriteFile(t, dir, "a.go", "package a\n")
		gittest.Git(t, dir, "init", "-q")
		gittest.Git(t, dir, "add", ".")
		gittest.Git(t, dir, "commit", "-qm", "init")
	}
	at := recorded(suite)
	served = []string{at}
	real, err := filepath.EvalSymlinks(filepath.Clean(at))
	if err != nil {
		t.Fatal(err)
	}
	codes[real] = stateCode{elements: 4}
	return f, suite
}

func amber(suite string) string { return filepath.Join(suite, "amber") }

func (f indexFixture) check(t *testing.T, dir string) repoCheck {
	t.Helper()
	var out repoCheck
	if code := f.decode(t, "index/folder", dir, &out); code != http.StatusOK {
		t.Fatalf("check %s: %d", dir, code)
	}
	return out
}

func (f indexFixture) start(t *testing.T, path string, repos ...string) (int, string) {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"path": path, "repos": repos})
	return f.post(t, "index", string(body))
}

func TestAFolderOfRepositoriesListsThem(t *testing.T) {
	f, suite := repoSetup(t, amber)
	got := f.check(t, suite)
	if got.Refusal != "" || len(got.Repos) != 3 || got.Repos[0].Path != "amber" || !got.Repos[0].Indexed || got.Repos[1].Indexed || got.Repos[1].Files != 1 || got.Repos[0].PartOf != "" {
		t.Errorf("%+v", got)
	}
	// The folder itself is still not one project.
	if code, out := f.post(t, "index", pathBody(suite)); code != http.StatusConflict {
		t.Errorf("as one project: %d %s", code, out)
	}
}

func TestOneBadRepositoryRefusesTheRequest(t *testing.T) {
	f, suite := repoSetup(t, amber)
	if err := os.Symlink(f.repo, filepath.Join(suite, "out")); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"..", "../../repo", "out", "amber/..", f.repo, "no-such"} {
		if code, out := f.start(t, suite, "birch", bad); code != http.StatusConflict || !strings.Contains(out, "not a repository of this folder") {
			t.Errorf("%q: %d %s", bad, code, out)
		}
	}
	for _, parent := range []string{f.home, filepath.Dir(f.home), f.leankg} {
		if code, _ := f.start(t, parent, "suite/birch"); code != http.StatusConflict {
			t.Errorf("parent %s: %d", parent, code)
		}
	}
	if code, _ := f.start(t, "", "birch"); code != http.StatusBadRequest {
		t.Errorf("no folder: %d", code)
	}
	if runs := f.idx.seen(); len(runs) != 0 {
		t.Errorf("ran %v", runs)
	}
}

func TestOneFailureDoesNotStopTheOtherRepositories(t *testing.T) {
	f, suite := repoSetup(t, amber)
	if code, out := f.start(t, suite, "birch", "cedar", "amber", "birch"); code != http.StatusAccepted {
		t.Fatalf("%d %s", code, out)
	}
	got := f.wait(t, " running", " waiting", "amber waiting")
	for _, j := range got.Jobs {
		if j.Batch != suite {
			t.Errorf("batch %q", j.Batch)
		}
	}
	f.idx.next <- nil
	f.wait(t, " done", " running", "amber waiting")
	f.idx.next <- errors.New("it broke")
	f.wait(t, " done", " failed", "amber running")
	f.idx.next <- nil
	got = f.wait(t, " done", " failed", "amber done")
	if got.Jobs[1].Reason != "it broke" || !got.Jobs[0].First || got.Jobs[2].First {
		t.Errorf("%+v", got.Jobs)
	}
	if runs := f.idx.seen(); !equalStrings(runs, []string{"birch", "cedar", "amber"}) || f.idx.most != 1 {
		t.Errorf("runs %v", runs)
	}
}

func TestStopDropsTheWaitingRepositories(t *testing.T) {
	f, suite := repoSetup(t, amber)
	f.start(t, suite, "birch", "cedar")
	f.wait(t, " running", " waiting")
	f.post(t, "index/stop", "")
	f.wait(t, " stopped", " stopped")
	if runs := f.idx.seen(); len(runs) != 1 {
		t.Errorf("runs %v", runs)
	}
}

// However the indexed repository or the folder is spelled, the run is of the
// recorded folder.
func TestAnIndexedRepositoryKeepsItsFolder(t *testing.T) {
	for name, c := range map[string]struct {
		recorded func(t *testing.T, suite string) string
		parent   func(suite string) string
	}{
		"trailing slash": {func(_ *testing.T, s string) string { return amber(s) + "/" }, func(s string) string { return s + "/" }},
		"through a link": {func(t *testing.T, s string) string {
			link := filepath.Join(filepath.Dir(s), "shortcut")
			if err := os.Symlink(amber(s), link); err != nil {
				t.Fatal(err)
			}
			return link
		}, func(s string) string { return s }},
		"another letter case": {func(t *testing.T, s string) string {
			other := filepath.Join(s, "AMBER")
			if _, err := os.Stat(other); err != nil {
				t.Skip("this disk tells letter cases apart")
			}
			return other
		}, func(s string) string { return filepath.Join(filepath.Dir(s), "Suite") }},
	} {
		t.Run(name, func(t *testing.T) {
			var at string
			f, suite := repoSetup(t, func(s string) string { at = c.recorded(t, s); return at })
			got := f.check(t, c.parent(suite))
			if len(got.Repos) != 3 || !got.Repos[0].Indexed {
				t.Fatalf("%+v", got)
			}
			if code, out := f.start(t, c.parent(suite), "amber"); code != http.StatusAccepted {
				t.Fatalf("%d %s", code, out)
			}
			want, _ := filepath.EvalSymlinks(filepath.Clean(at))
			jobs := f.wait(t, filepath.Base(want)+" running").Jobs
			if jobs[0].Root != want || jobs[0].First {
				t.Errorf("root %q, want %q; %+v", jobs[0].Root, want, jobs[0])
			}
		})
	}
}

func TestCodeStoredTwiceIsSaid(t *testing.T) {
	f, suite := repoSetup(t, func(s string) string { return s })
	if got := f.check(t, suite); got.PartOf != "suite" || got.Repos[1].PartOf != "suite" {
		t.Errorf("parent indexed as one project: %+v", got)
	}
	gittest.WriteFile(t, suite, "birch/docs/x.md", "x\n")
	if got := f.check(t, filepath.Join(suite, "birch", "docs")); got.PartOf != "suite" {
		t.Errorf("inside a project: %+v", got)
	}
	if got := f.check(t, filepath.Join(f.home)); got.Holds != "" {
		t.Errorf("a refused folder says nothing: %+v", got)
	}
	g, other := repoSetup(t, amber)
	gittest.WriteFile(t, other, "top/a.go", "package a\n")
	if err := os.RemoveAll(filepath.Join(other, "birch", ".git")); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(other, "cedar", ".git")); err != nil {
		t.Fatal(err)
	}
	if got := g.check(t, other); got.Holds != "amber" || len(got.Repos) != 0 || got.Refusal != "" {
		t.Errorf("holds a project: %+v", got)
	}
}

// A repository that also holds others offers both, and none is stored twice.
func TestAnUmbrellaRepositoryOffersBothChoices(t *testing.T) {
	var suite string
	f, _ := repoSetup(t, func(s string) string {
		suite = s
		gittest.WriteFile(t, s, "top.go", "package top\n")
		gittest.Git(t, s, "init", "-q")
		gittest.Git(t, s, "add", "top.go")
		gittest.Git(t, s, "commit", "-qm", "init")
		return s
	})
	got := f.check(t, suite)
	if len(got.Repos) != 3 || got.Refusal != "" || got.PartOf != "" || got.Repos[0].PartOf != "" {
		t.Errorf("%+v", got)
	}
	if code, out := f.post(t, "index", pathBody(suite)); code != http.StatusAccepted {
		t.Errorf("the repository itself: %d %s", code, out)
	}
}
