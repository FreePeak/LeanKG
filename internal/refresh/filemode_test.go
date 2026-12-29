package refresh

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/FreePeak/LeanKG/internal/embed"
	"github.com/FreePeak/LeanKG/internal/leankghome/modetest"
)

// The embed lock sits beside the store, so on the shared layout it can be what
// makes the LeanKG home.
func TestEmbedLockMakesAPrivateHome(t *testing.T) {
	modetest.PermissiveUmask(t)
	home := filepath.Join(t.TempDir(), "home")
	t.Setenv("LEANKG_HOME", home)
	t.Setenv("LEANKG_STORE_LAYOUT", "")
	noProvider := func(context.Context) (embed.Provider, func(), error) {
		return nil, nil, errors.New("no provider in this test")
	}

	_, skip, err := EmbedStage(context.Background(), nil, t.TempDir(), noProvider, "", EmbedPolicy{})
	if err != nil || skip == "" {
		t.Fatalf("skip = %q, err = %v, want a skipped run", skip, err)
	}

	modetest.Want(t, 0o700, home)
}
