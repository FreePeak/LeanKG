package core

import (
	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/pathguard"
)

// readFile is the text of the project file rel (relative to the project folder,
// with "/"), and the one way a query reads it: regular files below the folder
// only, no link followed, none over the size an index run takes
// (pathguard.Open). An error that is not fs.ErrNotExist is a file that was not
// checked: the answer is then not verified.
func (e *Engine) readFile(rel string) ([]byte, error) {
	return pathguard.ReadFile(e.projectDir, rel, index.MaxFileBytes(rel))
}
