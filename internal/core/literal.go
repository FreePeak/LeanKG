package core

import (
	"context"
	"slices"
	"strings"

	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/store"
)

// literalNote says why an answer about a literal constant is not verified.
const literalNote = "a literal constant: reads by a computed key, by destructuring or of its whole module are not all listed"

// namesLiteral reports whether one of names is a constant of index.LiteralKey.
// An answer with one as its subject, its target or a step of its path is not
// verified: Compact and Query, which every action passes, mark it.
func (e *Engine) namesLiteral(ctx context.Context, names ...string) (bool, error) {
	for _, name := range names {
		if name == "" {
			continue
		}
		seeds, _, _, err := e.resolveGraphSeeds(ctx, name)
		if err != nil {
			return false, err
		}
		for _, qn := range seeds {
			els, err := e.st.FindExact(ctx, qn)
			if err != nil {
				return false, err
			}
			if slices.ContainsFunc(els, func(el store.Element) bool { return el.Metadata[index.LiteralKey] == true }) {
				return true, nil
			}
		}
	}
	return false, nil
}

// markLiteral says in a structured answer that it is not verified, when a name
// asked about or a step of its path is a literal constant.
func (e *Engine) markLiteral(ctx context.Context, req QueryRequest, out map[string]any) error {
	to, _ := req.Args["to"].(string)
	path, _ := out["path"].([]string)
	reverse, _ := out["reverse_path"].([]string)
	literal, err := e.namesLiteral(ctx, slices.Concat([]string{req.Query, to}, path, reverse)...)
	if err != nil || !literal {
		return err
	}
	said, _ := out["not_searched"].(string)
	if !strings.Contains(said, literalNote) {
		out["not_searched"] = joinLines([]string{said, literalNote})
	}
	return nil
}
