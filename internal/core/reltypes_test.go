package core

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// Every relation type the source writes by name is one args.rel_type takes.
func TestRelTypesHoldsTheSourcesTypes(t *testing.T) {
	written := regexp.MustCompile(`(?:RelType:\s*|\b[Rr]el[A-Z]\w*\s*=\s*)"([a-z_]+)"`)
	_, self, _, _ := runtime.Caller(0) // other tests of this package change directory
	internal, found := os.DirFS(filepath.Dir(filepath.Dir(self))), 0
	err := fs.WalkDir(internal, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		src, err := fs.ReadFile(internal, path)
		if err != nil {
			return err
		}
		for _, m := range written.FindAllStringSubmatch(string(src), -1) {
			found++
			if !slices.Contains(relTypes, m[1]) {
				t.Errorf("internal/%s writes rel_type %q, which args.rel_type refuses", path, m[1])
			}
		}
		return nil
	})
	if err != nil || found < 40 {
		t.Fatalf("read %d writes of a relation type, err %v", found, err)
	}
}
