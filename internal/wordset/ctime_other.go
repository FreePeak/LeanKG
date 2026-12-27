//go:build !darwin && !linux

package wordset

import "io/fs"

// changeTime is unknown here: size, mode and mtime are all a record is held to.
func changeTime(fs.FileInfo) int64 { return 0 }
