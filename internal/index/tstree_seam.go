//go:build tstree

package index

import (
	"context"

	"github.com/FreePeak/LeanKG/internal/tstree"
)

// extractorTier marks a store this build extracted (see extractorVersion).
const extractorTier = "+tstree"

// tsExtract returns the definitions and calls of a file via the tree-sitter
// tier, or nil when no grammar is bundled (caller falls back to regex). ctx
// bounds the parse, which both are read from.
func tsExtract(ctx context.Context, src []byte, lang string) ([]indexDef, []parsedCall, error) {
	defs, calls, err := tstree.ExtractAll(ctx, src, lang)
	if err != nil {
		return nil, nil, err
	}
	found := make([]parsedCall, len(calls))
	for i, c := range calls {
		found[i] = parsedCall{caller: c.Caller, callee: c.Callee, line: c.Line}
	}
	out := make([]indexDef, len(defs))
	for i, d := range defs {
		out[i] = indexDef{Kind: d.Kind, Name: d.Name, StartLine: d.StartLine, EndLine: d.EndLine, Owner: d.Parent}
	}
	return out, found, nil
}
