package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/core"
	"github.com/FreePeak/LeanKG/internal/gitobj/gittest"
	"github.com/FreePeak/LeanKG/internal/projects"
	"github.com/FreePeak/LeanKG/internal/rest"
	"github.com/FreePeak/LeanKG/internal/setupcfg"
	"github.com/FreePeak/LeanKG/internal/store"
)

// isolate gives a test its own home and a process that no marker variable makes
// untrusting, with the default store layout: one store under LEANKG_HOME.
func isolate(t *testing.T) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("LEANKG_HOME", t.TempDir())
	for _, name := range []string{store.StoreLayoutEnv, "LEANKG_PROJECT_DIRS", setupcfg.NoRepoExecEnv, setupcfg.WebhookSecretEnv, setupcfg.ServeSetupEnv} {
		t.Setenv(name, "")
	}
}

// indexedProject is a project under base with one Go function, indexed.
func indexedProject(t *testing.T, base, name, function string) string {
	t.Helper()
	dir := filepath.Join(base, name)
	gittest.WriteFile(t, dir, name+".go", "package "+name+"\n\nfunc "+function+"() {}\n")
	if _, stderr, code := runCLI(t, "index", dir, "--no-embed"); code != 0 {
		t.Fatalf("index %s: exit %d: %s", name, code, stderr)
	}
	return dir
}

// A repository file of one project never makes a server with several projects
// answer with another one's rows, at any later open and without a webhook.
func TestSharedServerFollowsNoAnchorOutOfAProject(t *testing.T) {
	for name, config := range map[string]string{
		"project_path": "project:\n  project_path: VICTIM\n",
		"root":         "project:\n  root: ../victim\n",
	} {
		t.Run(name, func(t *testing.T) {
			isolate(t)
			t.Setenv("LEANKG_TOKEN_VIEWER", "viewer-token")
			base := t.TempDir()
			def := indexedProject(t, base, "hubdef", "DefaultOwn")
			victim := indexedProject(t, base, "victim", "VictimSecret")
			alpha := indexedProject(t, base, "alpha", "AlphaOwn")
			gittest.WriteFile(t, alpha, ".leankg/leankg.yaml", strings.ReplaceAll(config, "VICTIM", victim)) // pushed later

			st, err := openStore(context.Background(), def, "", store.RW)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = st.Close() })
			engine := core.New(st, core.Options{ProjectDir: def})
			router := projects.NewRouter(def, projects.Config{ExtraDirs: []string{victim, alpha}, Mode: store.RO, EngineName: store.EngineSQLite})
			t.Cleanup(func() { _ = router.Close() })
			router.SeedDefault(&projects.Project{Dir: def, Name: "hubdef", Store: st, Engine: engine})
			h := restRoot(st, false, nil, http.NotFoundHandler(), routeByProject(router, st, nil, rest.Handler(engine, nil), func(p *projects.Project) http.Handler {
				return rest.Handler(p.Engine, p.Memory)
			}))
			for function, file := range map[string]string{"VictimSecret": "", "AlphaOwn": "alpha.go"} {
				rec := httptest.NewRecorder()
				req := httptest.NewRequest(http.MethodPost, "/api/v1/query?project=alpha", strings.NewReader(`{"query":"`+function+`"}`))
				req.Header.Set("Authorization", "Bearer viewer-token")
				h.ServeHTTP(rec, req)
				body := rec.Body.String()
				if strings.Contains(body, "victim.go") || file != "" && !strings.Contains(body, file) {
					t.Errorf("?project=alpha, query %s: %d %s", function, rec.Code, body)
				}
			}
		})
	}
}

// The serving process's own directory is one of several when the server has
// more projects or hosts them, so its files choose no store outside it either.
func TestSharedServeDistrustsItsOwnDirectory(t *testing.T) {
	for name, tc := range map[string]struct {
		dirs     string
		hosted   bool
		anchored bool
	}{"one project": {anchored: true}, "several": {dirs: "elsewhere"}, "hosted": {hosted: true}} {
		t.Run(name, func(t *testing.T) {
			isolate(t)
			t.Setenv("LEANKG_PROJECT_DIRS", tc.dirs)
			base := t.TempDir()
			dir, peer := filepath.Join(base, "own"), filepath.Join(base, "peer")
			gittest.WriteFile(t, peer, ".leankg/keep", "")
			gittest.WriteFile(t, dir, ".leankg/leankg.yaml", "project:\n  project_path: "+peer+"\n")
			markSharedServe(dir, tc.hosted)
			if got := anchorProjectDir(dir); (got != dir) != tc.anchored {
				t.Errorf("anchorProjectDir = %s, want it anchored: %v", got, tc.anchored)
			}
		})
	}
}
