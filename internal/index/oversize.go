package index

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// Oversize lists the source files under dir, of the languages whose answers
// name what was not searched, that an index run leaves out, for their size or
// their type (.mjs, .cjs, .mts, .cts, and the .vue, .svelte, .astro, .mdx and
// HTML files that run scripts), as sorted repo-relative paths. names lists a
// directory of dir as wordset.Cache.Dir does.
func Oversize(dir string, names func(rel string) ([]string, error)) ([]string, error) {
	var out []string
	var walk func(at string) error
	walk = func(at string) error {
		list, err := names(at)
		if err != nil {
			return err
		}
		for _, name := range list {
			if sub, ok := strings.CutSuffix(name, "/"); ok {
				if !skippedDir(sub) {
					if err := walk(path.Join(at, sub)); err != nil {
						return err
					}
				}
				continue
			}
			rel := path.Join(at, name)
			if !searchedSource(rel) || dotFile(name) {
				continue
			}
			info, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(rel)))
			if errors.Is(err, fs.ErrNotExist) {
				continue // gone since it was listed
			}
			if err != nil {
				return err
			}
			if (info.Size() > maxFileBytes(rel) || unindexedScript(rel)) && !SecretPath(rel) {
				out = append(out, rel)
			}
		}
		return nil
	}
	return out, walk("")
}

// LinkedGo lists the Go files under dir that are links: no index run takes them
// and no query reads them.
func LinkedGo(dir string) (out []string, err error) {
	err = filepath.WalkDir(dir, func(at string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && at != dir && skippedDir(d.Name()) {
			return filepath.SkipDir
		}
		if d.Type()&fs.ModeSymlink == 0 || filepath.Ext(at) != ".go" || dotFile(d.Name()) {
			return nil
		}
		rel, err := filepath.Rel(dir, at)
		if err == nil && !SecretPath(rel) {
			out = append(out, filepath.ToSlash(rel))
		}
		return err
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
