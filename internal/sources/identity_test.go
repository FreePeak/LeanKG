package sources

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/gitobj/gittest"
)

func TestRepositoryIDNamesTheRepositoryNotTheURL(t *testing.T) {
	gittest.SkipWithoutGit(t)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	id := func(origin, sub string) string {
		t.Helper()
		dir := t.TempDir()
		gittest.Git(t, dir, "init")
		if origin != "" {
			gittest.Git(t, dir, "remote", "add", "origin", origin)
		}
		if sub != "" {
			dir = filepath.Join(dir, sub)
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		return RepositoryID(context.Background(), dir)
	}
	want := id("https://example.com/org/app.git", "")
	for _, same := range []string{"https://user:secret@EXAMPLE.com/org/app", "git@example.com:org/app.git", "ssh://git@example.com:22/org/app.git/"} {
		if got := id(same, ""); got != want {
			t.Errorf("%s gives another identity", same)
		}
	}
	for name, other := range map[string]string{
		"other repository": id("https://example.com/other/app.git", ""),
		"subdirectory":     id("https://example.com/org/app.git", "svc"),
	} {
		if other == want || other == "" {
			t.Errorf("%s: identity %q", name, other)
		}
	}
	if strings.Contains(want, "example") || len(want) != 64 {
		t.Errorf("identity %q is not a hash", want)
	}
	if got := id("", ""); got != "" {
		t.Errorf("no origin: %q", got)
	}
}
