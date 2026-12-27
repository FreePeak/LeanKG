package index

import (
	"io/fs"
	"path/filepath"
)

// Oversize lists the source files under dir, of the languages whose answers
// name what was not searched, that an index run leaves out, for their size or
// their type (.mjs, .cjs, .mts, .cts, and the .vue, .svelte, .astro, .mdx and
// HTML files that run scripts), as sorted repo-relative paths.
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
		case !d.Type().IsRegular() || !searchedSource(path) || dotFile(d.Name()):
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

// searchedSource reports whether an answer looks for a name in the file when the
// index left it out.
func searchedSource(path string) bool {
	switch extLang[filepath.Ext(path)] {
	case "go", "java", "kotlin", "swift", "objc", "dart":
		return true
	}
	return IsScriptSource(path)
}

// IsScriptSource reports a TypeScript or JavaScript file, or a file of a type
// that holds scripts.
func IsScriptSource(path string) bool { return IsScriptPath(path) || unindexedScript(path) }

// unindexedScript reports a file type that holds scripts and no index run takes.
func unindexedScript(rel string) bool {
	switch filepath.Ext(rel) {
	case ".mjs", ".cjs", ".mts", ".cts", ".vue", ".svelte", ".astro", ".mdx", ".html", ".htm":
		return true
	}
	return false
}
