package main

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/FreePeak/LeanKG/internal/core"
	"github.com/FreePeak/LeanKG/internal/store"
)

// compactSearchActions are the query actions that answer with a hit list.
var compactSearchActions = map[string]bool{"search": true, "exact": true, "fuzzy": true, "semantic": true}

// compactHits is one line per element, in the order given:
// "path:line name | source line".
func compactHits(els []store.Element) string {
	var b strings.Builder
	for _, el := range els {
		fmt.Fprintf(&b, "%s:%d %s", el.FilePath, el.LineStart, el.Name)
		if src := core.SourceLine(el, el.LineStart); src != "" {
			b.WriteString(" | " + src)
		}
		b.WriteByte('\n')
	}
	return b.String()
}

// compactAnswer renders a search answer's hits by line; ok is false for an
// answer with no hit list, which prints as JSON.
func compactAnswer(out map[string]any) (string, bool) {
	raw, err := json.Marshal(out["hits"])
	var els []store.Element
	if out["hits"] == nil || err != nil || json.Unmarshal(raw, &els) != nil {
		return "", false
	}
	s := compactHits(els)
	if len(els) == 0 {
		guidance, _ := out["guidance"].(string)
		s = strings.TrimSpace("-- no hits. "+guidance) + "\n"
	}
	if out["head_sync"] == store.HeadSyncStale {
		s += "-- index behind HEAD, run: leankg index .\n"
	}
	return s, true
}
