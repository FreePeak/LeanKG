package main

import (
	"context"
	"strings"

	"github.com/FreePeak/LeanKG/internal/core"
	"github.com/FreePeak/LeanKG/internal/store"
)

// relationWords are the leading words of a query text that ask for a relation
// rather than a search, each with the action that answers it.
var relationWords = map[string]string{
	"callers": "callers", "callees": "callees", "impact": "impact",
	"implementers": "implementers", "implements": "implementers", "path": "path",
}

// relationQuery reads "callers Name", "path A B" and the like. ok is false when
// the text is not that shape or its symbols are not all in the index, so it
// stays a search. hint is set for a path that names one end only.
func relationQuery(ctx context.Context, dir, text string) (action, symbol, to, hint string, ok bool) {
	words := strings.Fields(text)
	if len(words) < 2 || len(words) > 3 {
		return
	}
	action = relationWords[strings.ToLower(words[0])]
	if action == "" || (len(words) == 3 && action != "path") {
		return "", "", "", "", false
	}
	st, err := openStore(ctx, dir, "", store.RO)
	if err != nil {
		return "", "", "", "", false // the search path reports the store error
	}
	defer st.Close()
	engine := core.New(st, core.Options{ProjectDir: dir})
	defer engine.Close()
	for _, s := range words[1:] {
		if known, err := engine.Knows(ctx, s); err != nil || !known {
			return "", "", "", "", false
		}
	}
	symbol = words[1]
	switch {
	case len(words) == 3:
		to = words[2]
	case action == "path":
		hint = "for a call path run: leankg query " + core.ShellQuote(symbol) + " --action path --to <target>"
	}
	return action, symbol, to, hint, true
}
