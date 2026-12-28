package main

import (
	"context"
	"io/fs"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/FreePeak/LeanKG/internal/dashboard"
	"github.com/FreePeak/LeanKG/internal/projects"
	"github.com/FreePeak/LeanKG/internal/store"
	"github.com/FreePeak/LeanKG/internal/telemetry"
)

// listFixture is the shared store with an indexed default project, another
// indexed one, and a folder that was only registered and looked up in.
func listFixture(t *testing.T) (served, other, registered string) {
	t.Helper()
	isolateIndex(t)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv(store.StoreLayoutEnv, "")
	served, other = indexedRepo(t), indexedRepo(t)
	registered = writeSourceTree(t, 2)
	if err := cmdRegisterProject(context.Background(), []string{registered}); err != nil {
		t.Fatal(err)
	}
	led, err := telemetry.OpenStore(context.Background(), telemetry.Home(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer led.Close()
	call := telemetry.CallEvent{ID: "c1", TS: time.Now(), Method: telemetry.MethodToolsCall, Tool: "query", Action: "callers", Project: registered, Outcome: "ok"}
	if err := led.InsertCalls(context.Background(), []telemetry.CallEvent{call}); err != nil {
		t.Fatal(err)
	}
	return served, other, registered
}

func treeOf(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	if err := filepath.WalkDir(dir, func(p string, _ fs.DirEntry, err error) error {
		out = append(out, strings.TrimPrefix(p, dir))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

// What `serve --ui` lists it also routes MCP and REST calls to, so a page view
// adds no project and writes nothing.
func TestServeListsOnlyWhatItServes(t *testing.T) {
	served, other, registered := listFixture(t)
	for _, extra := range [][]string{nil, {registered}} {
		router := projects.NewRouter(served, projects.Config{Mode: store.RW, Memory: true, ExtraDirs: extra})
		defer router.Close()
		want, before := router.List(), treeOf(t, registered)
		usage, err := newUsageServer(router, dashboard.Options{UserHome: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		code, body := get(t, usage.API(), "", "/api/dashboard/v1/capabilities")
		if code != http.StatusOK || !strings.Contains(body, filepath.Base(served)) || strings.Contains(body, other) {
			t.Fatalf("%d %s", code, body)
		}
		if got := router.List(); !slices.Equal(got, want) || router.MultiProject() != (extra != nil) {
			t.Errorf("serving %v after a page view, %v before", got, want)
		}
		if got := treeOf(t, registered); !slices.Equal(got, before) {
			t.Errorf("a page view wrote %v", got)
		}
	}
}

// `leankg dashboard` lists every project with an index and opens only those.
func TestDashboardOpensOnlyProjectsWithAnIndex(t *testing.T) {
	served, other, registered := listFixture(t)
	var mu sync.Mutex
	var opened []any
	router := projects.NewRouter(served, projects.Config{Mode: store.RO, Logf: func(_ string, args ...any) {
		mu.Lock()
		defer mu.Unlock()
		opened = append(opened, args[1])
	}})
	defer router.Close()
	opts := dashboard.Options{UserHome: t.TempDir()}
	listRegistered(router, &opts)
	usage, err := newUsageServer(router, opts)
	if err != nil {
		t.Fatal(err)
	}
	code, body := get(t, usage.API(), "", "/api/dashboard/v1/capabilities")
	canon := func(dir string) string {
		real, err := filepath.EvalSymlinks(dir)
		if err != nil {
			t.Fatal(err)
		}
		return real
	}
	if code != http.StatusOK || !strings.Contains(body, filepath.Base(served)) || !strings.Contains(body, canon(other)) || strings.Contains(body, canon(registered)) {
		t.Fatalf("%d %s", code, body)
	}
	if slices.Contains(router.List(), canon(registered)) || slices.Contains(opened, any(canon(registered))) {
		t.Errorf("a folder without an index was added or opened: %v, %v", router.List(), opened)
	}
}
