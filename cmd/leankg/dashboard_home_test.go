package main

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/FreePeak/LeanKG/internal/auth"
	"github.com/FreePeak/LeanKG/internal/store"
	"github.com/FreePeak/LeanKG/internal/telemetry"
)

// The usage ledger is one per home. Accounts on in any store it holds calls
// of protect it, whatever project the dashboard is started in.
func TestUsageLedgerGateDoesNotDependOnTheFolder(t *testing.T) {
	accountEnv(t)
	guarded, mint := accountProject(t)
	open := t.TempDir()
	seedProjectDir(t, open, "Other")
	st, err := telemetry.OpenStore(context.Background(), telemetry.Home(), false)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.InsertCalls(context.Background(), []telemetry.CallEvent{{
		ID: "c1", TS: time.Now(), Method: telemetry.MethodToolsCall, Tool: "query", Action: "search", Project: guarded,
	}}); err != nil {
		t.Fatal(err)
	}
	_ = st.Close()
	const overview = "api/dashboard/v1/overview"
	admin := mint("admin")
	local := []string{"--project", open}
	remote := []string{"--project", open, "--allow-remote", "--token", "static-t0k"}
	for name, c := range map[string]struct {
		args   []string
		bearer string
		want   int
	}{
		"open project, nobody":         {local, "", 403},
		"open project, its admin":      {local, admin, 403},
		"open project, remote --token": {remote, "static-t0k", 403},
		"guarded project, nobody":      {[]string{"--project", guarded}, "", 401},
		"guarded project, admin":       {[]string{"--project", guarded}, admin, 200},
	} {
		if got := getRemote(t, c.args, c.bearer, overview); !slices.Equal(got, []int{c.want}) {
			t.Errorf("%s: %v, want %d", name, got, c.want)
		}
	}
}

// In the shared layout the accounts live in the shared store, so a folder that
// was never indexed sees them too.
func TestUsageLedgerGateInAnUnindexedFolder(t *testing.T) {
	accountEnv(t)
	t.Setenv("LEANKG_STORE_LAYOUT", "")
	st, err := openStore(context.Background(), t.TempDir(), "", store.RW)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, _, err := auth.Mint(context.Background(), st, auth.MintRequest{Name: "t", Role: "admin"}); err != nil {
		t.Fatal(err)
	}
	got := getRemote(t, []string{"--project", t.TempDir()}, "", "api/dashboard/v1/overview")
	if len(got) != 1 || got[0] == 200 {
		t.Errorf("unindexed folder, nobody: %v, want 401 or 403", got)
	}
}

// ledgerNaming writes a usage ledger that holds a call of dir.
func ledgerNaming(t *testing.T, dir string) {
	t.Helper()
	st, err := telemetry.OpenStore(context.Background(), telemetry.Home(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.InsertCalls(context.Background(), []telemetry.CallEvent{{
		ID: "c1", TS: time.Now(), Method: telemetry.MethodToolsCall, Tool: "query", Action: "search", Project: dir,
	}}); err != nil {
		t.Fatal(err)
	}
}

// damage leaves dir in each state in which its store cannot be read.
var damage = map[string]func(t *testing.T, dir string){
	"an empty store":   func(t *testing.T, dir string) { storeFile(t, dir, "") },
	"a damaged store":  func(t *testing.T, dir string) { storeFile(t, dir, strings.Repeat("not a database ", 200)) },
	"a file as folder": func(t *testing.T, dir string) { write(t, dir, "x") },
}

func storeFile(t *testing.T, dir, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, ".leankg"), 0o700); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, ".leankg", "leankg.db"), body)
}

func write(t *testing.T, path, body string) {
	t.Helper()
	if err := os.RemoveAll(path); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// A store that cannot be read closes the usage API, also for a server that never
// read it with accounts on, and the answer does not claim that accounts are on.
func TestUsageLedgerGateWithAnUnreadableStore(t *testing.T) {
	usage := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {})
	const path = "/api/dashboard/v1/overview"
	for name, breakIt := range damage {
		t.Run(name, func(t *testing.T) {
			accountEnv(t)
			dir := filepath.Join(t.TempDir(), "p")
			if err := os.Mkdir(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			ledgerNaming(t, dir)
			breakIt(t, dir)
			if code, body := get(t, guardHomeLedger(nil, usage), "", path); code != http.StatusForbidden || !strings.Contains(body, "cannot be read") {
				t.Errorf("accounts not known: %d %s, want 403 and the reason", code, body)
			}
		})
		t.Run(name+" that had accounts", func(t *testing.T) {
			accountEnv(t)
			dir, mint := accountProject(t)
			mint("admin")
			ledgerNaming(t, dir)
			h := guardHomeLedger(nil, usage)
			if code, _ := get(t, h, "", path); code != http.StatusForbidden {
				t.Fatalf("accounts on: %d", code)
			}
			breakIt(t, dir)
			for name, h := range map[string]http.Handler{"running server": h, "after a restart": guardHomeLedger(nil, usage)} {
				if code, _ := get(t, h, "", path); code != http.StatusForbidden {
					t.Errorf("%s, after the store broke: %d, want 403", name, code)
				}
			}
		})
	}
}
