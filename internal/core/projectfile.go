package core

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"slices"
	"strings"
	"sync"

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

// refused reports that err is a file that was not checked: one that is gone is
// none.
func refused(err error) bool { return err != nil && !errors.Is(err, fs.ErrNotExist) }

// notRead collects the files one answer could not read. The zero value is
// ready, and it is safe for concurrent use.
type notRead struct {
	mu    sync.Mutex
	files map[string]string // file -> why
}

// add records file when err says it was not checked.
func (n *notRead) add(file string, err error) {
	if !refused(err) {
		return
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.files == nil {
		n.files = map[string]string{}
	}
	n.files[file] = pathguard.Why(err)
}

// note is how every answer says it: "not read: <file>, <reason>", a line each,
// "" for none.
func (n *notRead) note() string {
	n.mu.Lock()
	defer n.mu.Unlock()
	var lines []string
	for _, file := range slices.Sorted(maps.Keys(n.files)) {
		if len(lines) == externalShown {
			lines = append(lines, fmt.Sprintf("not read: %d more files", len(n.files)-externalShown))
			break
		}
		lines = append(lines, OneLine("not read: "+file+", "+n.files[file]))
	}
	return strings.Join(lines, "\n")
}

// into adds the note to a structured answer.
func (n *notRead) into(resp map[string]any) {
	if note := n.note(); note != "" {
		was, _ := resp["not_searched"].(string)
		resp["not_searched"] = joinLines([]string{was, note})
	}
}

// notChecked leaves u not verified when note names files that were not read.
func (u *unresolvedSites) notChecked(note string) {
	if note != "" {
		u.Unsearched = joinLines(slices.Compact([]string{u.Unsearched, note}))
		u.Unverified = true
	}
}
