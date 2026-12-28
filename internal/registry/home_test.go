package registry

import (
	"path/filepath"
	"testing"
)

func TestPathFollowsLeankgHome(t *testing.T) {
	home, leankg := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("LEANKG_HOME", "")
	t.Setenv("LEANKG_HOME", leankg)
	if want := filepath.Join(leankg, "registry.json"); Path() != want {
		t.Errorf("Path() = %q, want %q", Path(), want)
	}
	t.Setenv("LEANKG_HOME", "")
	if want := filepath.Join(home, ".leankg", "registry.json"); Path() != want {
		t.Errorf("Path() = %q, want %q", Path(), want)
	}
}
