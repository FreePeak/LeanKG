package dashboard

// GET knowledge: `leankg harness status` for the source repositories among the
// served projects, read only.

import (
	"cmp"
	"log"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/FreePeak/LeanKG/internal/harnesssource"
	"github.com/FreePeak/LeanKG/internal/httpx"
	"github.com/FreePeak/LeanKG/internal/index"
)

const (
	stateInSync      = "in_sync"
	stateDiffers     = "differs"
	stateMissing     = "missing"
	stateUnsupported = "unsupported"
)

// worse ranks the states, so two targets of one item keep the one to act on.
var worse = map[string]int{stateUnsupported: 1, stateInSync: 2, stateMissing: 3, stateDiffers: 4}

type knowledgeSource struct {
	Name      string `json:"name"`
	PathLabel string `json:"path_label"`
}

type harnessCount struct {
	Name        string `json:"name"`
	InSync      int    `json:"in_sync"`
	Differs     int    `json:"differs"`
	Missing     int    `json:"missing"`
	Unsupported int    `json:"unsupported"`
}

type knowledgeItem struct {
	Name  string            `json:"name"`
	Kind  string            `json:"kind"`
	State map[string]string `json:"state"`
	Used  *int              `json:"used"` // nothing records use per item yet
}

type knowledge struct {
	Sources   []knowledgeSource `json:"sources"`
	Harnesses []harnessCount    `json:"harnesses"`
	Items     []knowledgeItem   `json:"items"`
	Command   string            `json:"command"`
	Hint      string            `json:"hint"`
}

const noSourceHint = "No harness source yet. A source is a repository with a harness.yaml; serve one with this dashboard to see what differs."

func (s *Server) knowledge(w http.ResponseWriter, r *http.Request) {
	rc, v, ok := s.view(w, r)
	if !ok {
		return
	}
	out := knowledge{Sources: []knowledgeSource{}, Harnesses: []harnessCount{}, Items: []knowledgeItem{}}
	var dirs []string
	if s.opts.Harness != nil && s.opts.Dirs != nil {
		for _, dir := range s.opts.Dirs() {
			if rc.chosen != nil && !rc.chosen[index.CanonicalRoot(dir)] || rc.chosen == nil && v.Project != "" && dir != v.Project {
				continue
			}
			if _, err := os.Stat(filepath.Join(dir, harnesssource.ManifestName)); err == nil {
				dirs = append(dirs, dir)
			}
		}
	}
	if len(dirs) == 0 {
		out.Hint = noSourceHint
		respondJSON(w, http.StatusOK, out)
		return
	}
	opts := *s.opts.Harness
	opts.Sources = dirs
	report, err := harnesssource.Status(opts)
	if err != nil {
		log.Printf("dashboard: harness status: %v", err)
		httpx.WriteMessage(w, http.StatusUnprocessableEntity, "harness status: "+err.Error())
		return
	}
	args := []string{}
	for _, dir := range dirs {
		out.Sources = append(out.Sources, knowledgeSource{Name: filepath.Base(dir), PathLabel: s.pathLabel(dir)})
		args = append(args, "--source "+s.pathLabel(dir))
	}
	harnesses := map[string]*harnessCount{}
	items := map[[2]string]*knowledgeItem{}
	for _, res := range report.Results {
		state := stateDiffers
		switch res.State {
		case harnesssource.StateOK:
			state = stateInSync
		case harnesssource.StateMissing:
			state = stateMissing
		case harnesssource.StateUnsupported:
			state = stateUnsupported
		}
		key := [2]string{res.Kind, cmp.Or(res.Name, res.Kind)}
		it := items[key]
		if it == nil {
			it = &knowledgeItem{Kind: key[0], Name: key[1], State: map[string]string{}}
			items[key] = it
		}
		if worse[state] > worse[it.State[res.Harness]] {
			it.State[res.Harness] = state
		}
	}
	for _, it := range items {
		for name, state := range it.State {
			h := harnesses[name]
			if h == nil {
				h = &harnessCount{Name: name}
				harnesses[name] = h
			}
			switch state {
			case stateInSync:
				h.InSync++
			case stateDiffers:
				h.Differs++
			case stateMissing:
				h.Missing++
			default:
				h.Unsupported++
			}
			if state == stateDiffers || state == stateMissing {
				out.Command = "leankg harness apply " + strings.Join(args, " ")
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(harnesses)) {
		out.Harnesses = append(out.Harnesses, *harnesses[name])
	}
	for _, it := range items {
		out.Items = append(out.Items, *it)
	}
	slices.SortFunc(out.Items, func(a, b knowledgeItem) int {
		return cmp.Or(strings.Compare(a.Kind, b.Kind), strings.Compare(a.Name, b.Name))
	})
	respondJSON(w, http.StatusOK, out)
}
