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
	if root == "" {
		return nil, &fs.PathError{Op: "open", Path: root, Err: fs.ErrNotExist}
	}
	// One call where no link is on the way to root either: see open_darwin.go.
	full := root + string(filepath.Separator) + rel
	fd, err := openAt(unix.AT_FDCWD, full, unix.RESOLVE_NO_SYMLINKS)
	if errors.Is(err, unix.ELOOP) {
		var dir int
		if dir, err = unix.Open(root, unix.O_PATH|unix.O_DIRECTORY|unix.O_CLOEXEC, 0); err != nil {
			return nil, &fs.PathError{Op: "open", Path: root, Err: err}
		}
		defer func() { _ = unix.Close(dir) }()
		fd, err = openAt(dir, rel, unix.RESOLVE_BENEATH|unix.RESOLVE_NO_SYMLINKS)
	}
	// A kernel before 5.6, or a sandbox that does not let openat2 through.
	if errors.Is(err, unix.ENOSYS) || errors.Is(err, unix.EPERM) {
		return walkNoLinks(root, rel)
	}
	if errors.Is(err, unix.ELOOP) {
		err = ErrLink
	}
	if err != nil {
		return nil, &fs.PathError{Op: "open", Path: rel, Err: err}
	}
	return os.NewFile(uintptr(fd), full), nil
}

// openAt opens path from the folder dir under the openat2 rules of resolve.
func openAt(dir int, path string, resolve uint64) (fd int, err error) {
	how := unix.OpenHow{Flags: unix.O_RDONLY | unix.O_NONBLOCK | unix.O_CLOEXEC, Resolve: resolve}
	for {
		fd, err = unix.Openat2(dir, path, &how)
		if !errors.Is(err, unix.EINTR) && !errors.Is(err, unix.EAGAIN) {
			return fd, err
		}
	}
}
