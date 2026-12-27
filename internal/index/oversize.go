package index

import (
	"io/fs"
	"path/filepath"
	"strings"
)

// Oversize lists the Go, TypeScript and JavaScript files under dir that an index
// run leaves out, for their size or their type (.mjs, .cjs, .mts, .cts, and the
// .vue, .svelte, .astro, .mdx and HTML files that run scripts), as sorted
// repo-relative paths.
func Oversize(dir string) ([]string, error) {
	var out []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case d.IsDir():
			if path != dir && skippedDir(d.Name()) {
				return filepath.SkipDir
			}
			return nil
		case !d.Type().IsRegular() || !strings.HasSuffix(path, ".go") && !IsScriptPath(path) && !unindexedScript(path) || dotFile(d.Name()):
			return nil
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		info, err := d.Info()
		if err != nil {
			return err
		}
		if (info.Size() > maxFileBytes(rel) || unindexedScript(rel)) && !SecretPath(rel) {
			out = append(out, rel)
		}
		return nil
	})
	return out, err
}

// unindexedScript reports a file type that holds scripts and no index run takes.
func unindexedScript(rel string) bool {
	switch filepath.Ext(rel) {
	case ".mjs", ".cjs", ".mts", ".cts", ".vue", ".svelte", ".astro", ".mdx", ".html", ".htm":
		return true
	}
	return false
}
