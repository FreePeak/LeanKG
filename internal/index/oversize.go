package index

import (
	"io/fs"
	"path/filepath"
)

// Oversize lists the source files under dir, of the languages whose answers
// name what was not searched, that an index run leaves out for their size, as
// sorted repo-relative paths.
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
		if info.Size() > maxFileBytes(rel) && !SecretPath(rel) {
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
	return false
}
