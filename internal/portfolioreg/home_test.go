package portfolioreg

import (
	"path/filepath"
	"testing"
)

func TestDBPathFollowsLeankgHome(t *testing.T) {
	home, leankg := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv(DBPathEnv, "")
	for env, want := range map[string]string{
		leankg: filepath.Join(leankg, "portfolio.db"),
		"":     filepath.Join(home, ".leankg", "portfolio.db"),
	} {
		t.Setenv("LEANKG_HOME", env)
		if got := DBPath(); got != want {
			t.Errorf("LEANKG_HOME=%q: DBPath() = %q, want %q", env, got, want)
		}
	}
	named := filepath.Join(home, "named.db")
	t.Setenv(DBPathEnv, named)
	t.Setenv("LEANKG_HOME", leankg)
	if got := DBPath(); got != named {
		t.Errorf("DBPath() = %q, want the %s path %q", got, DBPathEnv, named)
	}
}
