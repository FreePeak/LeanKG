package dashboard

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func pathBody(path string) string {
	b, _ := json.Marshal(map[string]any{"path": path, "confirm": true})
	return string(b)
}

// The disk takes these as the same folders as the refused ones.
func TestAnotherSpellingIsRefusedToo(t *testing.T) {
	f := indexSetup(t, nil)
	cases := map[string]string{}
	if _, err := os.Stat(filepath.Join(f.root, "HOME")); err == nil {
		cases[filepath.Join(f.root, "HOME")] = "home folder"
		cases[filepath.Join(f.root, "home", "LEANKG-HOME")] = "LeanKG's own"
	}
	const data = "/System/Volumes/Data"
	if _, err := os.Stat(data + f.home); err == nil {
		cases[data+f.home] = "home folder"
		cases[data+f.root] = "home folder"
		cases[data] = "home folder"
		cases[data+f.leankg] = "LeanKG's own"
	}
	if len(cases) == 0 {
		t.Skip("this disk has one spelling per folder")
	}
	for path, refusal := range cases {
		var got folderFacts
		f.decode(t, "index/folder", path, &got)
		if !strings.Contains(got.Refusal, refusal) {
			t.Errorf("%s: %+v", path, got)
		}
		if code, out := f.post(t, "index", pathBody(path)); code != http.StatusConflict {
			t.Errorf("start %s: %d %s", path, code, out)
		}
	}
	if len(f.idx.seen()) != 0 {
		t.Errorf("ran %v", f.idx.seen())
	}
}

func TestAChosenFolderIsSpelledAsOnDisk(t *testing.T) {
	f := indexSetup(t, nil)
	other := filepath.Join(f.root, "HOME", "Repo")
	if _, err := os.Stat(other); err != nil {
		t.Skip("this disk tells letter cases apart")
	}
	for _, path := range []string{other, "/System/Volumes/Data" + f.repo} {
		if _, err := os.Stat(path); err != nil {
			continue
		}
		var got folderFacts
		f.decode(t, "index/folder", path, &got)
		if got.Path != f.repo {
			t.Errorf("%s is shown as %s", path, got.Path)
		}
	}
}
