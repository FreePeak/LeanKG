package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/cliexit"
)

// TestPushAndPullExitNonZeroWhenTheRemoteRefuses: a rejected push or pull is a
// failed command, not a printed line with exit 0.
func TestPushAndPullExitNonZeroWhenTheRemoteRefuses(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("LEANKG_HOME", t.TempDir())
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "nope", http.StatusUnauthorized)
	}))
	defer remote.Close()

	for name, run := range map[string]func(context.Context, []string) error{"push": cmdPush, "pull": cmdPull} {
		t.Run(name, func(t *testing.T) {
			args := []string{"--remote", remote.URL, "--token", "t", "--project", t.TempDir()}
			if name == "push" {
				args = append(args, "--allow-empty")
			}
			err := run(context.Background(), args)
			var stderr strings.Builder
			if code := cliexit.Finish(err, io.Writer(&stderr)); code != 1 {
				t.Fatalf("%s against a refusing remote exits %d, want 1", name, code)
			}
		})
	}
}
