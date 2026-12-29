package pathguard

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// The refusals of Open and ReadFile. A file that is gone is fs.ErrNotExist, and
// one without permission fs.ErrPermission.
var (
	ErrLink       = errors.New("a symbolic link on the way")
	ErrNotRegular = errors.New("not a regular file")
	ErrTooLarge   = errors.New("over the size limit")
)

// Open opens the regular file rel below root for reading. It is how the text of
// a repository file is read after it was indexed: since then the file, or a
// folder above it, may have been replaced, and the repository is not trusted.
// No link below root is followed, as an index run takes none, so nothing
// outside root is reached; a FIFO does not block the open and is refused.
func Open(root, rel string) (*os.File, fs.FileInfo, error) {
	rel = filepath.FromSlash(rel)
	if !filepath.IsLocal(rel) {
		return nil, nil, &fs.PathError{Op: "open", Path: rel, Err: fs.ErrInvalid}
	}
	f, err := openNoLinks(root, rel)
	if err != nil {
		return nil, nil, err
	}
	info, err := f.Stat()
	if err == nil && !info.Mode().IsRegular() {
		err = &fs.PathError{Op: "open", Path: rel, Err: ErrNotRegular}
	}
	if err != nil {
		_ = f.Close()
		return nil, nil, err
	}
	return f, info, nil
}

// ReadFile is the content of the file Open opens, refused when it is over max
// bytes.
func ReadFile(root, rel string, max int64) ([]byte, error) {
	f, info, err := Open(root, rel)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return readCapped(f, info.Size(), rel, max)
}

func readCapped(f io.Reader, size int64, rel string, max int64) ([]byte, error) {
	if size <= max {
		var buf bytes.Buffer
		buf.Grow(int(size) + bytes.MinRead)
		// The file may grow while it is read.
		if _, err := buf.ReadFrom(io.LimitReader(f, max+1)); err != nil {
			return nil, err
		}
		if int64(buf.Len()) <= max {
			return buf.Bytes(), nil
		}
	}
	return nil, &fs.PathError{Op: "read", Path: rel, Err: ErrTooLarge}
}

// ReadInside is ReadFile for a configuration file (go.mod, tsconfig.json,
// package.json), which a walk of the folder reads through a link: a link that
// stays inside root is followed.
func ReadInside(root, rel string, max int64) ([]byte, error) {
	name := filepath.FromSlash(rel)
	if !filepath.IsLocal(name) {
		return nil, &fs.PathError{Op: "open", Path: rel, Err: fs.ErrInvalid}
	}
	// Most are reached through no link, and most that are asked for are not
	// there: one call settles both. os.Root walks the path part by part, so it
	// is kept for the link that has to be followed.
	f, err := openNoLinks(root, name)
	if errors.Is(err, ErrLink) {
		f, err = openInside(root, name)
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, &fs.PathError{Op: "open", Path: rel, Err: ErrNotRegular}
	}
	return readCapped(f, info.Size(), rel, max)
}

// openInside opens rel below root, following the links that stay inside.
func openInside(root, rel string) (*os.File, error) {
	dir, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer func() { _ = dir.Close() }()
	return dir.OpenFile(rel, os.O_RDONLY|nonblock, 0)
}

// CheckDir reports whether rel below root is a folder reached without a link.
func CheckDir(root, rel string) error {
	rel = filepath.FromSlash(rel)
	if !filepath.IsLocal(rel) {
		return &fs.PathError{Op: "open", Path: rel, Err: fs.ErrInvalid}
	}
	f, err := openNoLinks(root, rel)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err == nil && !info.IsDir() {
		err = &fs.PathError{Op: "open", Path: rel, Err: fs.ErrNotExist}
	}
	return err
}

// Why is the short reason of a refused read, without the path.
func Why(err error) string {
	for _, known := range []error{ErrLink, ErrNotRegular, ErrTooLarge} {
		if errors.Is(err, known) {
			return known.Error()
		}
	}
	if errors.Is(err, fs.ErrPermission) {
		return "no permission"
	}
	return "cannot be read"
}

// ReadRegular reads the file at path, which the caller has already confined: a
// FIFO does not block it and is refused, as is a device.
func ReadRegular(path string) ([]byte, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|nonblock, 0)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, &fs.PathError{Op: "read", Path: path, Err: ErrNotRegular}
	}
	return io.ReadAll(f)
}
