//go:build !darwin && !linux

package pathguard

import "os"

const nonblock = 0

// openNoLinks opens rel below root, refusing a link anywhere in rel.
func openNoLinks(root, rel string) (*os.File, error) { return walkNoLinks(root, rel) }
