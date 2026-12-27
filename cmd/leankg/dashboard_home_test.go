package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/FreePeak/LeanKG/internal/auth"
	"github.com/FreePeak/LeanKG/internal/dashboard"
	"github.com/FreePeak/LeanKG/internal/rest"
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
	path := filepath.Join(dir, ".leankg", "leankg.db")
	// Without its sidecars, or SQLite reads the old pages from the log.
	for _, side := range []string{"-wal", "-shm"} {
		_ = os.Remove(path + side)
	}
	write(t, path, body)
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

const usagePath = "/api/dashboard/v1/overview"

var usageStub = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {})

// openDashboard is the status an anonymous user of a dashboard gets that was
// just started in an indexed folder without accounts.
func openDashboard(t *testing.T) int {
	t.Helper()
	open := t.TempDir()
	seedProjectDir(t, open, "Other")
	got := getRemote(t, []string{"--project", open}, "", usagePath[1:])
	if len(got) != 1 {
		t.Fatalf("answers: %v", got)
	}
	return got[0]
}

// gatedProject is a project with accounts on that the ledger holds a call of.
func gatedProject(t *testing.T) (dir, db string) {
	t.Helper()
	accountEnv(t)
	dir, mint := accountProject(t)
	mint("admin")
	ledgerNaming(t, dir)
	return dir, filepath.Join(dir, ".leankg", "leankg.db")
}

func rename(t *testing.T, dir string) {
	t.Helper()
	if err := os.Rename(dir, dir+"-moved"); err != nil {
		t.Fatal(err)
	}
}

// accountsOff revokes every token of the store of dir.
func accountsOff(t *testing.T, dir string) {
	t.Helper()
	st, err := openFixtureStore(filepath.Join(dir, ".leankg", "leankg.db"), store.RW)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	tokens, err := st.TokenList(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, tok := range tokens {
		if err := st.TokenRevoke(context.Background(), tok.ID, time.Now().Unix()); err != nil {
			t.Fatal(err)
		}
	}
}

func purgeAll(t *testing.T) {
	t.Helper()
	if err := cmdTelemetry(context.Background(), []string{"purge", "--all"}); err != nil {
		t.Fatal(err)
	}
}

// The ledger remembers the stores it saw with accounts on. One of them that is
// moved or damaged keeps the usage data closed; accounts off again opens it.
func TestUsageLedgerRemembersStoresWithAccounts(t *testing.T) {
	for name, c := range map[string]struct {
		change func(t *testing.T, dir, db string)
		want   int
	}{
		"accounts on":    {func(*testing.T, string, string) {}, 403},
		"folder renamed": {func(t *testing.T, dir, _ string) { rename(t, dir) }, 403},
		"store damaged":  {func(t *testing.T, dir, _ string) { damage["a damaged store"](t, dir) }, 403},
		"folder a file":  {func(t *testing.T, dir, _ string) { write(t, dir, "x") }, 403},
		"dangling symlink": {func(t *testing.T, _, db string) {
			if err := os.Remove(db); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(db+"-nowhere", db); err != nil {
				t.Fatal(err)
			}
		}, 403},
		"accounts off again": {func(t *testing.T, dir, _ string) { accountsOff(t, dir) }, 200},
		"off, seen, then renamed": {func(t *testing.T, dir, _ string) {
			accountsOff(t, dir)
			openDashboard(t)
			rename(t, dir)
		}, 200},
		"purge --all, then renamed": {func(t *testing.T, dir, _ string) {
			purgeAll(t)
			rename(t, dir)
		}, 403},
		"purge --all, accounts on": {func(t *testing.T, _, _ string) { purgeAll(t) }, 403},
		"purge from the dashboard, then renamed": {func(t *testing.T, dir, _ string) {
			srv, err := newUsageServer(nil, dashboard.Options{UserHome: t.TempDir()})
			if err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest(http.MethodPost, "/api/dashboard/v1/consent", strings.NewReader(`{"capture":"off","purge":true}`))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Origin", "http://"+req.Host)
			_, settings := get(t, srv.API(), "", "/api/dashboard/v1/consent")
			var csrf struct {
				Token string `json:"csrf_token"`
			}
			if err := json.Unmarshal([]byte(settings), &csrf); err != nil {
				t.Fatal(err)
			}
			req.Header.Set("X-CSRF-Token", csrf.Token)
			rec := httptest.NewRecorder()
			srv.API().ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("purge: %d %s", rec.Code, rec.Body)
			}
			rename(t, dir)
		}, 403},
	} {
		t.Run(name, func(t *testing.T) {
			dir, db := gatedProject(t)
			c.change(t, dir, db)
			if got := openDashboard(t); got != c.want {
				t.Errorf("after a restart: %d, want %d", got, c.want)
			}
		})
	}
}

// A store that was never seen with accounts on closes nothing, readable or not.
func TestUsageLedgerStoreNeverSeenWithAccounts(t *testing.T) {
	for name, breakIt := range damage {
		t.Run(name, func(t *testing.T) {
			accountEnv(t)
			dir := filepath.Join(t.TempDir(), "p")
			if err := os.Mkdir(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			ledgerNaming(t, dir)
			breakIt(t, dir)
			if got := openDashboard(t); got != http.StatusOK {
				t.Errorf("%d, want 200", got)
			}
		})
	}
	t.Run("busy database", func(t *testing.T) {
		accountEnv(t)
		dir := t.TempDir()
		storeFile(t, dir, "") // a folder for the store, which is then made and closed
		path := filepath.Join(dir, ".leankg", "leankg.db")
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		st, err := openFixtureStore(path, store.RW)
		if err != nil {
			t.Fatal(err)
		}
		if err := errors.Join(st.Migrate(context.Background()), st.Close()); err != nil {
			t.Fatal(err)
		}
		ledgerNaming(t, dir)
		db, err := sql.Open("sqlite", filepath.Join(dir, ".leankg", "leankg.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		db.SetMaxOpenConns(1)
		for _, q := range []string{"PRAGMA locking_mode=EXCLUSIVE", "BEGIN EXCLUSIVE", "CREATE TABLE busy(x)"} {
			if _, err := db.ExecContext(context.Background(), q); err != nil {
				t.Fatal(err)
			}
		}
		if got := openDashboard(t); got != http.StatusOK {
			t.Errorf("%d, want 200", got)
		}
	})
}

// olderLedger takes the ledger back to the schema before gated_stores.
func olderLedger(t *testing.T) {
	t.Helper()
	ledgerExec(t, "DROP TABLE IF EXISTS gated_stores", "DELETE FROM meta WHERE key = 'gated_scan'",
		"DELETE FROM schema_migrations WHERE version = 5")
}

func ledgerExec(t *testing.T, queries ...string) {
	t.Helper()
	db, err := sql.Open("sqlite", telemetry.DBPath(telemetry.Home()))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, q := range queries {
		if _, err := db.ExecContext(context.Background(), q); err != nil {
			t.Fatal(err)
		}
	}
}

// The migration remembers the stores of the projects an older ledger holds.
func TestUsageLedgerOfTheOlderSchema(t *testing.T) {
	dir, _ := gatedProject(t)
	olderLedger(t)
	if got := openDashboard(t); got != http.StatusForbidden {
		t.Errorf("migrated: %d, want 403", got)
	}
	rename(t, dir)
	if got := openDashboard(t); got != http.StatusForbidden {
		t.Errorf("then renamed: %d, want 403", got)
	}
}

// A purge of an older ledger checks its projects before their rows go.
func TestUsageLedgerPurgeOfTheOlderSchema(t *testing.T) {
	dir, _ := gatedProject(t)
	olderLedger(t)
	purgeAll(t)
	rename(t, dir)
	if got := openDashboard(t); got != http.StatusForbidden {
		t.Errorf("%d, want 403", got)
	}
}

// Accounts switched on by a build that remembered nothing: a process of that
// store that serves the ledger remembers it.
func TestUsageLedgerRemembersWhenServing(t *testing.T) {
	dir, _ := gatedProject(t)
	ledgerExec(t, "DELETE FROM gated_stores")
	getRemote(t, []string{"--project", dir}, "", usagePath[1:])
	rename(t, dir)
	if got := openDashboard(t); got != http.StatusForbidden {
		t.Errorf("%d, want 403", got)
	}
}

func TestTelemetryAccountsForget(t *testing.T) {
	dir, db := gatedProject(t)
	forget := func() error {
		return cmdTelemetry(context.Background(), []string{"accounts", "--forget", db})
	}
	if err := forget(); err == nil {
		t.Fatal("forgot a store that is readable and has accounts on")
	}
	rename(t, dir)
	if got := openDashboard(t); got != http.StatusForbidden {
		t.Fatalf("renamed: %d, want 403", got)
	}
	if code, body := get(t, guardHomeLedger(nil, usageStub), "", usagePath); !strings.Contains(body, "leankg telemetry accounts") {
		t.Errorf("the refusal does not say how to continue: %d %s", code, body)
	}
	if err := forget(); err != nil {
		t.Fatal(err)
	}
	if got := openDashboard(t); got != http.StatusOK {
		t.Errorf("forgotten: %d, want 200", got)
	}
	if err := forget(); err == nil {
		t.Error("forgetting a store that is not remembered succeeded")
	}
	st, err := telemetry.OpenStore(context.Background(), telemetry.Home(), true)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if calls, err := st.Calls(context.Background(), telemetry.CallFilter{}); err != nil || len(calls) != 1 {
		t.Errorf("history: %d calls, %v", len(calls), err)
	}
}

// A project path a caller sends is recorded only when it resolved to a project,
// so a request cannot put a path of its choice into the ledger.
func TestLedgerRecordsOnlyResolvedProjects(t *testing.T) {
	for name, send := range map[string]func(r grantRig, rec telemetry.Recorder){
		"REST": func(r grantRig, rec telemetry.Recorder) {
			h := rest.NewCaptureHandler(rec, telemetry.TransportREST).Wrap(r.restHandler())
			for _, p := range []string{"/etc/hosts", "alpha"} {
				get(r.t, h, "", "/api/v1/search?q=main&project="+p)
			}
		},
		"MCP": func(r grantRig, rec telemetry.Recorder) {
			h := r.mcpHandler(rec)
			for _, p := range []string{"/etc/hosts", "alpha"} {
				callTool(h, "", "status", `{"project":"`+p+`"}`)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			accountEnv(t)
			r := newGrantRig(t)
			st, err := telemetry.OpenStore(context.Background(), telemetry.Home(), false)
			if err != nil {
				t.Fatal(err)
			}
			rec := telemetry.NewRecorder(context.Background(), st, telemetry.Metadata, 0)
			send(r, rec)
			if err := rec.Close(); err != nil {
				t.Fatal(err)
			}
			if st, err = telemetry.OpenStore(context.Background(), telemetry.Home(), true); err != nil {
				t.Fatal(err)
			}
			defer st.Close()
			calls, err := st.Calls(context.Background(), telemetry.CallFilter{})
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, c := range calls {
				if c.Project != "" {
					got = append(got, filepath.Base(c.Project))
				} else {
					got = append(got, "")
				}
			}
			slices.Sort(got)
			if want := []string{"", "alpha"}; !slices.Equal(got, want) {
				t.Errorf("recorded projects %q, want %q", got, want)
			}
			if code := openDashboard(t); code != http.StatusOK {
				t.Errorf("dashboard after the requests: %d, want 200", code)
			}
		})
	}
}
