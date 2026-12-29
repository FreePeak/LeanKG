package pathguard

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

const nonblock = unix.O_NONBLOCK

// openNoLinks opens rel below root, refusing a link anywhere in rel.
func openNoLinks(root, rel string) (*os.File, error) {
	// Most project folders are reached through no link, and then one call opens
	// the file and looks at every part of its path. Opening the folder first
	// costs a second lookup for each file, much of the time of an answer that
	// reads thousands. The path is not cleaned, which would change what a ".."
	// after a link in root means.
	if root == "" {
		return nil, &fs.PathError{Op: "open", Path: root, Err: fs.ErrNotExist}
	}
	full := root + string(filepath.Separator) + rel
	fd, err := openAt(unix.AT_FDCWD, full)
	// The link may be in root itself, which is allowed: look again from inside.
	if errors.Is(err, unix.ELOOP) {
		var dir int
		if dir, err = unix.Open(root, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0); err != nil {
			return nil, &fs.PathError{Op: "open", Path: root, Err: err}
		}
		defer func() { _ = unix.Close(dir) }()
		fd, err = openAt(dir, rel)
	}
	if errors.Is(err, unix.ELOOP) {
		err = ErrLink
	}
	if err != nil {
		return nil, &fs.PathError{Op: "open", Path: rel, Err: err}
	}
	return os.NewFile(uintptr(fd), full), nil
}

// openAt opens path from the folder dir, through no link.
func openAt(dir int, path string) (fd int, err error) {
	for {
		fd, err = unix.Openat(dir, path, unix.O_RDONLY|unix.O_NONBLOCK|unix.O_NOFOLLOW_ANY|unix.O_CLOEXEC, 0)
		if !errors.Is(err, unix.EINTR) {
			return fd, err
		}
	}
}
