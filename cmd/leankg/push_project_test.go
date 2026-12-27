package main

import (
	"context"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/FreePeak/LeanKG/internal/cliexit"
	"github.com/FreePeak/LeanKG/internal/projects"
	"github.com/FreePeak/LeanKG/internal/store"
)

// TestPushSelectsTheHubProjectUnderTheGrant: ?project= on --remote writes that
// project's store, and the token's project grant decides who may. The env token
// is set too, so a token minted in the home store must still be known on the
// routed project.
func TestPushSelectsTheHubProjectUnderTheGrant(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("LEANKG_HOME", t.TempDir())
	r := newGrantRig(t)
	t.Setenv("LEANKG_TOKEN_ADMIN", "env-admin")
	hub := httptest.NewServer(r.restHandler())
	t.Cleanup(hub.Close)
	token := r.mint("contributor", "project:alpha")

	client := filepath.Join(t.TempDir(), "svc-a")
	seedProjectDir(t, client, "Pushed")
	push := func(project string) int {
		err := cmdPush(context.Background(), []string{"--remote", hub.URL + "?project=" + project, "--token", token, "--project", client})
		return cliexit.Finish(err, t.Output())
	}

	if code := push("alpha"); code != 0 {
		t.Fatalf("granted push exited %d", code)
	}
	alpha, err := store.OpenBackend(context.Background(), store.OpenOptions{ProjectDir: r.alpha, Engine: store.EngineSQLite, Mode: store.RO})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = alpha.Close() })
	if got, err := alpha.FindExact(context.Background(), "pkg.Pushed"); err != nil || len(got) != 1 {
		t.Fatalf("alpha after the push: %v, %v", got, err)
	}
	if code := push("beta"); code != 1 {
		t.Fatalf("push outside the grant exited %d, want 1", code)
	}

	// Hosted: the routed store is read-only, so the push is refused.
	router := projects.NewRouter(r.gamma, projects.Config{ExtraDirs: []string{r.alpha}, Mode: store.RW, EngineName: store.EngineSQLite, Hosted: true})
	t.Cleanup(func() { _ = router.Close() })
	r.router = router
	hosted := httptest.NewServer(r.restHandler())
	t.Cleanup(hosted.Close)
	hub = hosted
	if code := push("alpha"); code != 1 {
		t.Fatalf("push to a hosted routed project exited %d, want 1", code)
	}
}
