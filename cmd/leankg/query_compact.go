package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/FreePeak/LeanKG/internal/cliexit"
	"github.com/FreePeak/LeanKG/internal/core"
	"github.com/FreePeak/LeanKG/internal/store"
)

// compactCandidates caps the candidates an ambiguous symbol lists.
const compactCandidates = 20

// compactRelations is `query --action callers|callees|impact --compress`: one
// line per result and one summary line. It reads the store only, so it starts
// no language detection and no embedder. suffix completes the command an
// ambiguous symbol suggests.
func compactRelations(ctx context.Context, dir, verb, symbol string, depth, limit int, suffix string) error {
	st, err := openStore(ctx, dir, "", store.RO)
	if err != nil {
		return fatalJSON(err)
	}
	defer st.Close()
	engine := core.New(st, core.Options{ProjectDir: dir})
	defer engine.Close()
	res, err := engine.Relations(ctx, verb, symbol, depth, limit)
	var unknown *core.UnknownSymbolError
	if errors.As(err, &unknown) {
		fmt.Fprintln(os.Stderr, unknown.Error())
		return cliexit.Code(1)
	}
	if err != nil {
		return fatalJSON(err)
	}
	fmt.Print(renderRelations(verb, symbol, suffix, res))
	return nil
}

func renderRelations(verb, symbol, suffix string, res core.Relations) string {
	var b strings.Builder
	if len(res.Candidates) > 0 {
		fmt.Fprintf(&b, "ambiguous: %d symbols match %s; run one:\n", len(res.Candidates), symbol)
		for _, qn := range res.Candidates[:min(len(res.Candidates), compactCandidates)] {
			fmt.Fprintf(&b, "leankg query %s%s\n", shellQuote(qn), suffix)
		}
		if n := len(res.Candidates) - compactCandidates; n > 0 {
			fmt.Fprintf(&b, "(%d more: qualify the name)\n", n)
		}
		return b.String()
	}
	for _, r := range res.Rows {
		b.WriteString(r.File)
		sep := ":"
		for _, line := range r.Lines {
			b.WriteString(sep + strconv.Itoa(line))
			sep = ","
		}
		fmt.Fprintf(&b, " %s %s d%d", strings.TrimPrefix(r.Symbol, r.File+"::"), r.Rel, r.Depth)
		if r.Doubt != "" {
			b.WriteString(" ?" + r.Doubt)
		}
		if r.Changed {
			b.WriteString(" (file changed)")
		}
		b.WriteByte('\n')
	}
	fmt.Fprintf(&b, "-- %s of %s: %d, ", verb, res.Seed, res.Total)
	switch {
	case len(res.Rows) < res.Total:
		fmt.Fprintf(&b, "cut to %d (--limit %d for all)", len(res.Rows), res.Total)
	case res.Partial:
		b.WriteString("partial (traversal budget)")
	default:
		b.WriteString("complete")
	}
	if res.Uncertain > 0 {
		fmt.Fprintf(&b, "; %d uncertain (?)", res.Uncertain)
	}
	switch {
	case res.Head == store.HeadSyncStale:
		b.WriteString("; index behind HEAD, run: leankg index .")
	case res.Dirty > 0:
		fmt.Fprintf(&b, "; index lacks %d uncommitted files", res.Dirty)
	case res.Head == store.FreshnessPossiblyStale:
		b.WriteString("; index possibly stale")
	default:
		b.WriteString("; index fresh")
	}
	b.WriteByte('\n')
	return b.String()
}
