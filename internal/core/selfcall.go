package core

import (
	"context"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"

	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/store"
)

// A declaration that calls itself is no caller of itself: the index makes no
// edge for it, and no total counts it. Whoever changes its signature has to
// change that line too, so a callers answer names it.

// selfCalls is the lines on which each of the elements calls itself. The index
// does not keep them, so the source is read.
func (e *Engine) selfCalls(ctx context.Context, reads qnReads, qns []string) (map[string][]int, error) {
	out := map[string][]int{}
	for _, qn := range qns {
		el, ok, err := elementByQN(ctx, reads, qn)
		if err != nil {
			return nil, err
		}
		if !ok || !runs(el.ElementType) {
			continue
		}
		if lines := e.selfCallLines(el); len(lines) > 0 {
			out[qn] = lines
		}
	}
	return out, nil
}

// selfCallLines reads el's own file. Go and the script languages are the ones
// that resolve a use to its declaration.
func (e *Engine) selfCallLines(el store.Element) []int {
	goFile := path.Ext(el.FilePath) == ".go"
	if e.projectDir == "" || !goFile && !index.IsScriptPath(el.FilePath) ||
		!filepath.IsLocal(filepath.FromSlash(el.FilePath)) {
		return nil
	}
	src, err := os.ReadFile(filepath.Join(e.projectDir, filepath.FromSlash(el.FilePath)))
	if err != nil {
		return nil // the answer's state already says when the index is behind
	}
	var lines []int
	if goFile {
		uses, err := index.GoUses(src)
		if err != nil {
			return nil
		}
		_, owner, _ := receiverOf(el.QualifiedName)
		for _, u := range uses {
			own := !u.Method && u.Import == ""
			if el.ElementType == "method" {
				own = u.Method && u.RecvType == owner
			}
			if own && u.Call && u.Name == el.Name && u.Line >= el.LineStart && u.Line <= el.LineEnd {
				lines = append(lines, u.Line)
			}
		}
	} else {
		scan := index.NewTSScan(e.projectDir, []string{el.FilePath})
		scan.Add(scan.Parse(el.FilePath, src))
		uses, _ := scan.Uses(el.FilePath)
		for _, u := range uses {
			if u.Call && u.Source == el.QualifiedName && u.Target == el.QualifiedName {
				lines = append(lines, u.Line)
			}
		}
	}
	slices.Sort(lines)
	return slices.Compact(lines)
}

// selfCallSites is the recursion of the seeds as "file:line", nil without one.
func (e *Engine) selfCallSites(ctx context.Context, reads qnReads, seeds []string) ([]string, error) {
	calls, err := e.selfCalls(ctx, reads, seeds)
	var out []string
	for _, qn := range seeds {
		for _, line := range calls[qn] {
			out = append(out, fmt.Sprintf("%s:%d", fileOfQN(qn), line))
		}
	}
	return out, err
}
