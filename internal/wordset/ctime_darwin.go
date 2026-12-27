package wordset

import (
	"io/fs"
	"syscall"
)

// changeTime is when the file system last changed the file, 0 when unknown.
func changeTime(info fs.FileInfo) int64 {
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		return st.Ctimespec.Nano()
	}
	return 0
}
