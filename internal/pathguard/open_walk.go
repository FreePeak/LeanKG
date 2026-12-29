//go:build !darwin

package pathguard

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// walkNoLinks is openNoLinks where the kernel has no single call for it: each
// part of rel is looked at through an os.Root, which also keeps a link put
// there in between from leading out.
func walkNoLinks(root, rel string) (*os.File, error) {
	dir, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer func() { _ = dir.Close() }()
	parts := strings.Split(filepath.Clean(rel), string(filepath.Separator))
	for i := range parts {
		info, err := dir.Lstat(filepath.Join(parts[:i+1]...))
		if err != nil {
			return nil, err
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			return nil, &fs.PathError{Op: "open", Path: rel, Err: ErrLink}
		}
		if i == len(parts)-1 && !info.Mode().IsRegular() && !info.IsDir() {
			return nil, &fs.PathError{Op: "open", Path: rel, Err: ErrNotRegular}
		}
	}
	return dir.OpenFile(rel, os.O_RDONLY|nonblock, 0)
}
