package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/FreePeak/LeanKG/internal/dashboard"
	"github.com/FreePeak/LeanKG/internal/gitobj/gittest"
	"github.com/FreePeak/LeanKG/internal/projects"
	"github.com/FreePeak/LeanKG/internal/store"
)

func elementCount(t *testing.T, dir string) int {
	t.Helper()
	code, err := openCodeReadOnly(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer code.close()
	all, err := code.engine.GraphElements(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return len(all)
}

// One repository is indexed by the CLI; later its parent is added.
func TestAnEarlierRepositoryStaysOneProjectWhenItsParentIsAdded(t *testing.T) {
	needCLI(t)
	gittest.SkipWithoutGit(t)
	isolateIndex(t)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	parent, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"amber", "birch"} {
		dir := filepath.Join(parent, name)
		gittest.WriteFile(t, dir, "a.go", "package a\n\nfunc "+strings.ToUpper(name)+"() {}\n")
		gittest.Git(t, dir, "init", "-q")
		gittest.Git(t, dir, "add", ".")
		gittest.Git(t, dir, "commit", "-qm", "init")
	}
	amber := filepath.Join(parent, "amber")
	if err := cmdIndex(context.Background(), []string{amber}); err != nil {
		t.Fatal(err)
	}
	before := elementCount(t, amber)
	served := indexedRepo(t)
	router := projects.NewRouter(served, projects.Config{Mode: store.RO})
	defer router.Close()
	opts := dashboard.Options{UserHome: t.TempDir(), Index: childIndex(cliBin, "")}
	listRegistered(router, &opts)
	srv, err := newUsageServer(router, opts)
	if err != nil {
		t.Fatal(err)
	}
	call := func(method, path, token, body string) (int, string) {
		req := httptest.NewRequest(method, "/api/dashboard/v1/"+path, strings.NewReader(body))
		req.RemoteAddr, req.Host = "127.0.0.1:50000", "127.0.0.1:19502"
		req.Header.Set("Origin", "http://127.0.0.1:19502")
		req.Header.Set("X-CSRF-Token", token)
		rec := httptest.NewRecorder()
		srv.API().ServeHTTP(rec, req)
		return rec.Code, rec.Body.String()
	}
	var state struct {
		Token   string `json:"csrf_token"`
		Running bool   `json:"running"`
		Jobs    []struct{ State, Reason string }
	}
	_, body := call(http.MethodGet, "index", "", "")
	if err := json.Unmarshal([]byte(body), &state); err != nil {
		t.Fatal(err, body)
	}
	asked, _ := json.Marshal(map[string]any{"path": parent, "repos": []string{"amber", "birch"}})
	if code, out := call(http.MethodPost, "index", state.Token, string(asked)); code != http.StatusAccepted {
		t.Fatalf("%d %s", code, out)
	}
	for end := time.Now().Add(60 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		_, body = call(http.MethodGet, "index", "", "")
		if err := json.Unmarshal([]byte(body), &state); err != nil {
			t.Fatal(err, body)
		}
		if !state.Running {
			break
		}
		if time.Now().After(end) {
			t.Fatal("still running", body)
		}
	}
	for _, j := range state.Jobs {
		if j.State != "done" {
			t.Fatalf("%s", body)
		}
	}
	if after := elementCount(t, amber); after != before || before == 0 {
		t.Errorf("elements %d before, %d after", before, after)
	}
	_, body = call(http.MethodGet, "capabilities", "", "")
	if n := strings.Count(body, `"name":"amber"`); n != 1 || !strings.Contains(body, `"name":"birch"`) {
		t.Errorf("%d projects named amber: %s", n, body)
	}
}
