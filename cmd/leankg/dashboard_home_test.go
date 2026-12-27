package main

import (
	"context"
	"slices"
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
