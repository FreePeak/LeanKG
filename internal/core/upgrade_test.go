package core_test

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/core"
	"github.com/FreePeak/LeanKG/internal/errs"
	"github.com/FreePeak/LeanKG/internal/portfolioreg"
	"github.com/FreePeak/LeanKG/internal/store"
)

// A folder of repositories that meets a registry of an older leankg says so,
// and names a command that rebuilds it.
func TestParentFolderOverARegistryOfAnOlderLeanKG(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "portfolio.db")
	t.Setenv("LEANKG_PORTFOLIO_DB", path)
	old, err := store.OpenBackend(ctx, store.OpenOptions{DBPath: path, Engine: store.EngineSQLite, Mode: store.RW})
	if err != nil {
		t.Fatal(err)
	}
	if err := old.(*store.Store).MigrateBefore(ctx, 25); err != nil {
		t.Fatal(err)
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	const why, run = "older leankg", "leankg index <dir>"
	says := func(from, got string) {
		t.Helper()
		if !strings.Contains(got, why) || !strings.Contains(got, run) {
			t.Errorf("%s: %q", from, got)
		}
	}
	_, err = portfolioreg.Projects(ctx, portfolioreg.Options{})
	if err == nil {
		t.Fatal("the old registry was read")
	}
	says("registry", err.Error())

	// The server of a folder of repositories: no index run has written its store.
	st, err := store.OpenBackend(ctx, store.OpenOptions{DBPath: filepath.Join(t.TempDir(), "s.db"), Mode: store.RW})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	e := core.New(st, core.Options{ProjectDir: t.TempDir()})
	for _, req := range []core.QueryRequest{{Action: "callers", Query: "Get"}, {Query: "Get"}} {
		req.Format = core.FormatCompact
		ans, err := e.QueryAnswer(ctx, req)
		got := ans.Text
		if err != nil {
			got = err.Error() + " " + errorHint(err)
		}
		says("query "+req.Action, got)
	}
	status, err := e.Status(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := status["registry_unreadable"].(string)
	says("status", got)
}

func errorHint(err error) string {
	var coded *errs.Error
	if errors.As(err, &coded) {
		return coded.Fix
	}
	return ""
}
