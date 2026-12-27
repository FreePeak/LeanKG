package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/gitobj/gittest"
	"github.com/FreePeak/LeanKG/internal/setupcfg"
	"github.com/FreePeak/LeanKG/internal/store"
)

// wantRefusal checks that serve refused and named what the operator needs.
func wantRefusal(t *testing.T, err error, mentions ...string) {
	t.Helper()
	if err == nil {
		t.Error("serve started, want a refusal")
		return
	}
	for _, m := range mentions {
		if !strings.Contains(err.Error(), m) {
			t.Errorf("refusal does not mention %q: %v", m, err)
		}
	}
}

// A listening server does not start on a store a repository file names: whoever
// can push would swap the accounts that guard it.
func TestListeningServeRefusesAStoreTheRepositoryNames(t *testing.T) {
	const standalone = "db:\n  standalone_db_path: pushed.db\n"
	const pgURL = "db:\n  url: postgres://u@127.0.0.1:1/d\n"
	for _, tc := range []struct {
		name, file, body string
		env              map[string]string
		args             []string
		refused          []string
	}{
		{name: "standalone path", file: "leankg.yaml", body: standalone,
			refused: []string{"leankg.yaml", "db.standalone_db_path", "LEANKG_DB_PATH", "--db"}},
		{name: "a broken key elsewhere does not hide it", file: "leankg.yaml", body: standalone + "mcp: 5\n",
			refused: []string{"db.standalone_db_path"}},
		{name: "the environment names the store", file: "leankg.yaml", body: standalone,
			env: map[string]string{store.StandalonePathEnv: "operator.db"}},
		{name: "--db names the store", file: "leankg.yaml", body: standalone, args: []string{"--db", "operator.db"}},
		{name: "the operator trusts the repository", file: "leankg.yaml", body: standalone,
			env: map[string]string{setupcfg.TrustRepoEnv: "1"}},
		{name: "trust is ignored with a webhook secret", file: "leankg.yaml", body: standalone,
			env:     map[string]string{setupcfg.TrustRepoEnv: "1", setupcfg.WebhookSecretEnv: "s3cret"},
			refused: []string{"db.standalone_db_path"}},
		{name: "several projects", file: "leankg.yaml", body: standalone,
			env: map[string]string{"LEANKG_PROJECT_DIRS": "elsewhere"}, refused: []string{"db.standalone_db_path"}},
		{name: "db.url under postgres", file: "leankg.yaml", body: pgURL, args: []string{"--engine", "postgres"},
			refused: []string{"leankg.yaml", "db.url", "LEANKG_PG_URL"}},
		{name: "db.url is not used under sqlite", file: "leankg.yaml", body: pgURL},
	} {
		t.Run(tc.name, func(t *testing.T) {
			serveEnv(t)
			dir := t.TempDir()
			gittest.WriteFile(t, dir, tc.file, tc.body)
			for k, v := range tc.env {
				if k == store.StandalonePathEnv {
					v = filepath.Join(t.TempDir(), v)
				}
				t.Setenv(k, v)
			}
			args := tc.args
			if len(args) == 2 && args[0] == "--db" {
				args = []string{"--db", filepath.Join(t.TempDir(), args[1])}
			}
			t.Chdir(dir)
			err := startServe(t, dir, args...)
			if tc.refused == nil {
				if err != nil {
					t.Errorf("serve refused: %v", err)
				}
				return
			}
			wantRefusal(t, err, tc.refused...)
			if _, serr := os.Stat(filepath.Join(dir, "pushed.db")); serr == nil {
				t.Error("the refused serve created the store the repository named")
			}
		})
	}
}

// A store file that git tracks was written by whoever committed it, accounts
// and all.
func TestListeningServeRefusesACommittedStore(t *testing.T) {
	gittest.SkipWithoutGit(t)
	for name, committed := range map[string]struct{ file, link string }{
		"database":           {file: ".leankg/leankg.db"},
		"write-ahead log":    {file: ".leankg/leankg.db-wal"},
		"a link to a folder": {file: "elsewhere/keep", link: "elsewhere"},
		"a link to outside":  {link: "outside"},
	} {
		t.Run(name, func(t *testing.T) {
			serveEnv(t)
			t.Setenv(store.StoreLayoutEnv, store.StoreLayoutProject)
			dir := t.TempDir()
			gittest.Git(t, dir, "init", "-q")
			if committed.file != "" {
				gittest.WriteFile(t, dir, committed.file, "planted")
				gittest.Git(t, dir, "add", "-f", committed.file)
			}
			if committed.link != "" {
				target := committed.link
				if target == "outside" {
					target = filepath.Join(t.TempDir(), "made")
				}
				if err := os.Symlink(target, filepath.Join(dir, ".leankg")); err != nil {
					t.Fatal(err)
				}
				gittest.Git(t, dir, "add", "-f", ".leankg")
			}
			wantRefusal(t, startServe(t, dir), "git tracks", "LEANKG_DB_PATH", "--db")
		})
	}
}

// The setups leankg writes itself name no store and no root outside the
// project, so they still start: also reached through a link to the project.
func TestListeningServeStartsOnAnOrdinarySetup(t *testing.T) {
	for name, args := range map[string][]string{
		"index":         {"index", ".", "--no-embed"},
		"setup --index": {"setup", "--index"},
	} {
		for _, layout := range []string{"", store.StoreLayoutProject} {
			t.Run(name+" "+layout, func(t *testing.T) {
				serveEnv(t)
				t.Setenv(store.StoreLayoutEnv, layout)
				dir := filepath.Join(t.TempDir(), "proj")
				gittest.WriteFile(t, dir, "a.go", "package a\n\nfunc A() {}\n")
				gittest.Git(t, dir, "init", "-q")
				gittest.Git(t, dir, "add", "a.go")
				t.Setenv("LEANKG_PROJECT_DIRS", dir)
				if _, stderr, code := runCLIIn(t, dir, args...); code != 0 {
					t.Fatalf("%v: exit %d: %s", args, code, stderr)
				}
				t.Setenv("LEANKG_PROJECT_DIRS", "")
				written, err := os.ReadFile(filepath.Join(dir, ".leankg", "leankg.yaml"))
				if err != nil {
					t.Logf("%v wrote no .leankg/leankg.yaml", args)
				} else if !strings.Contains(string(written), "project_path") {
					t.Errorf("no anchor in the written config:\n%s", written)
				}
				alias := filepath.Join(t.TempDir(), "alias")
				if err := os.Symlink(dir, alias); err != nil {
					t.Fatal(err)
				}
				for _, served := range []string{dir, alias} {
					if err := startServe(t, served); err != nil {
						t.Errorf("serve %s refused: %v", served, err)
					}
				}
			})
		}
	}
}

// A listening server does not move to a root the repository names outside
// itself: it would serve whatever is there.
func TestListeningServeRefusesARootOutsideTheRepository(t *testing.T) {
	for _, tc := range []struct {
		name, config string
		env          map[string]string
		refused      bool
	}{
		{name: "project_path", config: "project:\n  project_path: OUTSIDE\n", refused: true},
		{name: "root", config: "project:\n  root: ../outside\n", refused: true},
		{name: "the environment names the store, so nothing moves", config: "project:\n  project_path: OUTSIDE\n",
			env: map[string]string{store.StandalonePathEnv: "operator.db"}},
		{name: "the operator trusts the repository", config: "project:\n  project_path: OUTSIDE\n",
			env: map[string]string{setupcfg.TrustRepoEnv: "1"}},
		{name: "trust is ignored with a webhook secret", config: "project:\n  project_path: OUTSIDE\n",
			env: map[string]string{setupcfg.TrustRepoEnv: "1", setupcfg.WebhookSecretEnv: "s3cret"}, refused: true},
		{name: "a folder of the repository", config: "project:\n  root: src\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			serveEnv(t)
			t.Setenv(store.StoreLayoutEnv, store.StoreLayoutProject)
			base := t.TempDir()
			dir, outside := filepath.Join(base, "repo"), filepath.Join(base, "outside")
			gittest.WriteFile(t, outside, ".leankg/keep", "")
			gittest.WriteFile(t, dir, "src/.leankg/keep", "")
			gittest.WriteFile(t, dir, ".leankg/leankg.yaml", strings.ReplaceAll(tc.config, "OUTSIDE", outside))
			for k, v := range tc.env {
				if k == store.StandalonePathEnv {
					v = filepath.Join(t.TempDir(), v)
				}
				t.Setenv(k, v)
			}
			err := startServe(t, dir)
			if !tc.refused {
				if err != nil {
					t.Errorf("serve refused: %v", err)
				}
				return
			}
			wantRefusal(t, err, filepath.Join(dir, ".leankg", "leankg.yaml"), "project.project_path or project.root", "--project", "LEANKG_DB_PATH")
		})
	}
}

// Serving a folder of a checkout may anchor at the checkout: that is inside
// the repository.
func TestListeningServeFollowsAnAnchorInsideTheRepository(t *testing.T) {
	gittest.SkipWithoutGit(t)
	serveEnv(t)
	t.Setenv(store.StoreLayoutEnv, store.StoreLayoutProject)
	dir := t.TempDir()
	gittest.Git(t, dir, "init", "-q")
	gittest.WriteFile(t, dir, ".leankg/keep", "")
	gittest.WriteFile(t, dir, "src/.leankg/leankg.yaml", "project:\n  project_path: "+dir+"\n")
	if err := startServe(t, filepath.Join(dir, "src")); err != nil {
		t.Errorf("serve refused: %v", err)
	}
}
