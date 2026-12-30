package main

import (
	"context"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/FreePeak/LeanKG/internal/gitobj/gittest"
	"github.com/FreePeak/LeanKG/internal/store"
)

// A server started in a parent folder with the per-project layout answers from
// the repositories below, also after it ran there once and was restarted.
func TestServeInAParentFolderAnswersFromBelow(t *testing.T) {
	needCLI(t)
	gittest.SkipWithoutGit(t)
	serveEnv(t)
	isolateIndex(t)
	t.Setenv(store.StoreLayoutEnv, store.StoreLayoutProject)
	parent := filepath.Join(t.TempDir(), "parent")
	const uses = "package x\n\nfunc Target() {}\n\nfunc Use() { Target() }\n"
	parentRepo(t, parent, "a", uses)
	parentRepo(t, parent, "b", uses)
	if err := cmdIndex(context.Background(), []string{"--no-embed", "--repos", parent}); err != nil {
		t.Fatal(err)
	}
	addr := "127.0.0.1:" + freePortStr(t)
	stop := startStopped(t, "--project", parent, "--rest", addr)
	out := postQuery(t, addr, `{"action":"callers","query":"Target","format":"compact"}`)
	for _, want := range []string{"a/src/x.go:5", "b/src/x.go:5"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in: %s", want, out)
		}
	}
	// JSON asks one project only: it says so, and never "nothing indexed".
	for _, body := range []string{
		`{"action":"callers","query":"Target"}`,
		`{"action":"search","query":"Target","format":"json"}`,
		`{"action":"explain","query":"Target"}`,
		// A request cannot choose a repository below: the remedy is a server.
		`{"action":"explain","query":"Target","project":"` + filepath.ToSlash(filepath.Join(parent, "a")) + `"}`,
	} {
		out := postQuery(t, addr, body)
		if strings.Contains(out, "no elements indexed") || !strings.Contains(out, "leankg serve --project") || !strings.Contains(out, "a, b") {
			t.Errorf("%s answered: %s", body, out)
		}
	}
	// The remedy the message names works: one repository asked by itself.
	one := filepath.Join(parent, "a")
	if err := cmdQuery(context.Background(), []string{"Target", "--project", one}); err != nil {
		t.Errorf("query --project: %v", err)
	}
	oneAddr := "127.0.0.1:" + freePortStr(t)
	startStopped(t, "--project", one, "--rest", oneAddr)
	if code, out := post(t, oneAddr, "/api/v1/query", `{"action":"explain","query":"Target"}`); code != http.StatusOK {
		t.Errorf("serve --project on one repository: %d %s", code, out)
	}
	stop()
	addr = "127.0.0.1:" + freePortStr(t)
	startStopped(t, "--project", parent, "--rest", addr)
	if out := postQuery(t, addr, `{"action":"callers","query":"Target","format":"compact"}`); !strings.Contains(out, "a/src/x.go:5") {
		t.Errorf("after a restart: %s", out)
	}
	// The web view sends no format: it is told to choose a repository.
	web := "127.0.0.1:" + freePortStr(t)
	stopWeb := startStopped(t, "--project", parent, "--ui", web, "--rest", "127.0.0.1:"+freePortStr(t))
	code, asked := post(t, web, "/api/query-graph", `{"question":"who calls Target"}`)
	searched, found := send(t, http.MethodGet, web, "/api/search?q=Target", "")
	for _, got := range []struct {
		code int
		out  string
	}{{code, asked}, {searched, found}} {
		if got.code != http.StatusBadRequest || !strings.Contains(got.out, "choose one repository") || strings.Contains(got.out, "format=") {
			t.Errorf("web view answered %d: %s", got.code, got.out)
		}
	}
	stopWeb()
	oneWeb := "127.0.0.1:" + freePortStr(t)
	startStopped(t, "--project", one, "--ui", oneWeb, "--rest", "127.0.0.1:"+freePortStr(t))
	post(t, oneWeb, "/api/query-graph", `{"question":"who calls Target"}`) // waits for the listener
	if code, out := send(t, http.MethodGet, oneWeb, "/api/search?q=Target", ""); code != http.StatusOK || !strings.Contains(out, "x.go") {
		t.Errorf("web view of one repository: %d %s", code, out)
	}
}

// In a parent folder too, serve reads the store that `auth` writes there: a
// token made beside a running server closes the gate, and it stays closed with
// its accounts after a restart.
func TestServeInAParentFolderKeepsTheGate(t *testing.T) {
	needCLI(t)
	gittest.SkipWithoutGit(t)
	serveEnv(t)
	isolateIndex(t)
	t.Setenv(store.StoreLayoutEnv, store.StoreLayoutProject)
	const query = `{"action":"callers","query":"Target","format":"compact"}`
	const account = `{"email":"o@x.test","password":"password123","name":"o"}`
	for name, closeGate := range map[string]func(parent, addr string){
		"CLI token": func(parent, _ string) {
			if err := cmdAuth(context.Background(), []string{"token", "create", "--name", "t", "--role", "admin", "--project", parent}); err != nil {
				t.Fatal(err)
			}
		},
		"REST account and token": func(_, addr string) {
			if code, out := post(t, addr, "/api/v1/auth/register", account); code >= 300 {
				t.Fatalf("first account: %d %s", code, out)
			}
			// The token is what closes the gate; an account alone does not.
			if code, out := post(t, addr, "/api/v1/auth/token", `{"role":"admin","name":"t"}`); code >= 300 {
				t.Fatalf("first token: %d %s", code, out)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			parent := filepath.Join(t.TempDir(), "parent")
			parentRepo(t, parent, "a", "package x\n\nfunc Target() {}\n")
			if err := cmdIndex(context.Background(), []string{"--no-embed", "--repos", parent}); err != nil {
				t.Fatal(err)
			}
			addr := "127.0.0.1:" + freePortStr(t)
			stop := startStopped(t, "--project", parent, "--rest", addr)
			if code, out := post(t, addr, "/api/v1/query", query); code != http.StatusOK {
				t.Fatalf("before the gate: %d %s", code, out)
			}
			closeGate(parent, addr)
			if code, out := post(t, addr, "/api/v1/query", query); code != http.StatusUnauthorized {
				t.Errorf("running server, no token: %d %s", code, out)
			}
			stop()
			addr = "127.0.0.1:" + freePortStr(t)
			startStopped(t, "--project", parent, "--rest", addr)
			if code, out := post(t, addr, "/api/v1/query", query); code != http.StatusUnauthorized {
				t.Errorf("after a restart, no token: %d %s", code, out)
			}
			if name != "REST account and token" {
				return
			}
			if code, out := post(t, addr, "/api/v1/auth/register", account); code != http.StatusBadRequest {
				t.Errorf("after a restart, a first account again: %d %s", code, out)
			}
		})
	}
}

// postQuery posts body to the query route once the server listens.
func postQuery(t *testing.T, addr, body string) string {
	t.Helper()
	_, out := post(t, addr, "/api/v1/query", body)
	return out
}

// post posts body to path once the server listens.
func post(t *testing.T, addr, path, body string) (int, string) {
	t.Helper()
	return send(t, http.MethodPost, addr, path, body)
}

// send sends one JSON request once the server listens.
func send(t *testing.T, method, addr, path, body string) (int, string) {
	t.Helper()
	for start := time.Now(); ; time.Sleep(20 * time.Millisecond) {
		req, err := http.NewRequest(method, "http://"+addr+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		res, err := http.DefaultClient.Do(req)
		if err == nil {
			defer res.Body.Close()
			out, err := io.ReadAll(res.Body)
			if err != nil {
				t.Fatal(err)
			}
			return res.StatusCode, string(out)
		}
		if time.Since(start) > 30*time.Second {
			t.Fatal(err)
		}
	}
}
