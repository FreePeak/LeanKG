package ccmemory

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/FreePeak/LeanKG/internal/memory"
)

// hiddenFile lists the Claude Code memories an agent forgot or superseded.
// LeanKG cannot delete those files, so recall and the session hook drop their
// rows instead. A mark names the row and its content_id, so it stops applying
// when the file's content changes. It sits beside the notes, not in the derived
// files, so a rebuild keeps it.
const hiddenFile = "hidden.jsonl"

type hiddenMark struct {
	ID           string `json:"id"`
	ContentID    string `json:"content_id"`
	SupersededBy string `json:"superseded_by,omitempty"`
}

func hiddenPath(central string) string {
	return filepath.Join(central, notesDir, hiddenFile)
}

func hiddenKey(id, contentID string) string { return id + "\x00" + contentID }

func markOf(row memory.Entry, supersededBy string) hiddenMark {
	return hiddenMark{ID: metaString(row, "document_id"), ContentID: metaString(row, "content_id"), SupersededBy: supersededBy}
}

// readHidden returns the hidden set. A missing file hides nothing; any other
// read error is returned, so no reader shows what an agent asked to drop.
func readHidden(central string) (map[string]bool, error) {
	data, err := os.ReadFile(hiddenPath(central))
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]bool{}, nil
	}
	if err != nil {
		return nil, fileError(hiddenPath(central), err)
	}
	out := map[string]bool{}
	for line := range strings.SplitSeq(string(data), "\n") {
		var m hiddenMark
		if json.Unmarshal([]byte(line), &m) == nil && m.ID != "" {
			out[hiddenKey(m.ID, m.ContentID)] = true
		}
	}
	return out, nil
}

// addHidden appends marks to the hidden file. Callers hold the sync lock.
func addHidden(central string, marks []hiddenMark) error {
	data, err := os.ReadFile(hiddenPath(central))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fileError(hiddenPath(central), err)
	}
	var b strings.Builder
	b.Write(data)
	enc := json.NewEncoder(&b)
	for _, m := range marks {
		if err := enc.Encode(m); err != nil {
			return err
		}
	}
	return writeNoteFile(central, hiddenPath(central), b.String())
}
