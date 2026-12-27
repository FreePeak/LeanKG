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
func compactRelations(ctx context.Context, dir, verb, symbol string, depth, limit int, scope, suffix string) error {
	st, err := openStore(ctx, dir, "", store.RO)
	if err != nil {
		return fatalJSON(err)
	}
	defer st.Close()
	engine := core.New(st, core.Options{ProjectDir: dir})
	defer engine.Close()
	res, err := engine.Relations(ctx, verb, symbol, depth, limit, scope)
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
	if len(res.Groups) > 0 {
		fmt.Fprintf(&b, "%d symbols match %s, each answered below:\n", len(res.Groups), symbol)
		for _, g := range res.Groups {
			b.WriteString(renderRelations(verb, g.Seed, suffix, g))
		}
		return b.String()
	}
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
		for i, src := range r.Source {
			switch {
			case src == "":
			case i == 0:
				b.WriteString(" | " + src)
			default:
				fmt.Fprintf(&b, "\n  :%d | %s", r.Lines[i], src)
			}
		}
		b.WriteByte('\n')
	}
	for _, site := range res.Possible {
		at, src, _ := strings.Cut(site, " | ")
		fmt.Fprintf(&b, "%s possible | %s\n", at, src)
	}
	if n := res.PossibleTotal - len(res.Possible); n > 0 {
		fmt.Fprintf(&b, "(%d more possible sites not listed)\n", n)
	}
	if res.Note != "" {
		b.WriteString(res.Note + "\n")
	}
	for _, line := range res.Uncommitted {
		b.WriteString("uncommitted: " + line + "\n")
	}
	if n := res.UncommittedTotal - len(res.Uncommitted); n > 0 {
		fmt.Fprintf(&b, "(%d more uncommitted lines)\n", n)
	}
	if res.Stale > 0 {
		fmt.Fprintf(&b, "(%d dropped: the uncommitted file no longer holds the name there)\n", res.Stale)
	}
	seed := res.Seed
	if res.SeedsUsed > 0 {
		seed += fmt.Sprintf(" (%d seeds)", res.SeedsUsed)
	}
	var walked []string
	if res.Depth > 0 {
		walked = append(walked, "depth "+strconv.Itoa(res.Depth))
	}
	if res.ProdOnly {
		walked = append(walked, "tests left out")
	}
	if res.Added {
		walked = append(walked, "only in uncommitted files")
	}
	if len(walked) > 0 {
		seed += " (" + strings.Join(walked, ", ") + ")"
	}
	atLeast := func(lower bool) string {
		if lower {
			return "at least "
		}
		return ""
	}
	fmt.Fprintf(&b, "-- %s of %s: %s%d%s, ", verb, seed, atLeast(res.Partial), res.Total, core.InTests(res.InTests))
	switch {
	case len(res.Rows) < res.Total:
		fmt.Fprintf(&b, "cut to %d (--limit %d for all)", len(res.Rows), res.Total)
	case res.Partial:
		b.WriteString("partial (traversal budget)")
	case res.PossibleTotal > 0:
		fmt.Fprintf(&b, "%s%d possible%s, receiver not resolved", atLeast(res.PossibleAtLeast), res.PossibleTotal, core.InTests(res.PossibleTests))
		// The possible sites may not be all of them either.
		if res.Unverified {
			b.WriteString(", not verified")
		}
	case res.UncommittedTotal > 0:
		fmt.Fprintf(&b, "%d uncommitted lines not resolved", res.UncommittedTotal)
	case res.Unverified:
		b.WriteString("not verified for unresolved call sites")
	case res.ByFramework && res.Total == 0:
		b.WriteString("not complete: the framework calls it")
	default:
		b.WriteString("complete")
	}
	if res.PossibleTotal > 0 && (len(res.Rows) < res.Total || res.Partial) {
		fmt.Fprintf(&b, "; %s%d possible%s, receiver not resolved", atLeast(res.PossibleAtLeast), res.PossibleTotal, core.InTests(res.PossibleTests))
	}
	if res.Uncertain > 0 {
		fmt.Fprintf(&b, "; %d uncertain (?)", res.Uncertain)
	}
	switch {
	case res.Head == store.HeadSyncStale:
		b.WriteString("; index behind HEAD, run: leankg index .")
	case res.UncommittedTotal > 0 || res.Stale > 0:
		b.WriteString("; uncommitted changes")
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
