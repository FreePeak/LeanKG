package core

import (
	"context"
	"slices"
)

// A callers row on a line that no element's text holds gets that line from the
// file. It is added text: a size limit takes it back before it takes a row.

// addedLines is what one request knows of the lines it added: used says some
// were, bare asks for none.
type addedLines struct{ used, bare bool }

type addedKey struct{}

// unheldLines is line n of file for such a row, "" where the file no longer has
// the lines the index read or cannot be read.
func (e *Engine) unheldLines(ctx context.Context) func(file string, n int) (string, error) {
	var indexed func(string) bool
	read := e.sourceLines()
	added, _ := ctx.Value(addedKey{}).(*addedLines)
	return func(file string, n int) (string, error) {
		if added != nil && added.bare {
			return "", nil
		}
		if indexed == nil {
			var err error
			if indexed, err = e.asIndexed(ctx); err != nil {
				return "", err
			}
		}
		if !indexed(file) {
			return "", nil
		}
		text, err := read(file, n)
		if err != nil {
			return "", nil
		}
		if added != nil && text != "" {
			added.used = true
		}
		return text, nil
	}
}

// unadded is res, over its size by over bytes, without enough of what was added
// to its rows: the source lines from the end first, then the variable names
// longer than "(module)". False when res holds none of them.
func unadded(res Relations, over int) (Relations, bool) {
	took := false
	var lines, names func(*Relations)
	lines = func(res *Relations) {
		res.Groups = slices.Clone(res.Groups)
		for i := len(res.Groups) - 1; i >= 0; i-- {
			lines(&res.Groups[i])
		}
		res.Rows = slices.Clone(res.Rows)
		for i := len(res.Rows) - 1; i >= 0 && over > 0; i-- {
			r := &res.Rows[i]
			for over > 0 && len(r.added) > 0 {
				at := r.added[len(r.added)-1]
				r.added = r.added[:len(r.added)-1]
				if at >= len(r.Source) { // the limit cut the line
					continue
				}
				r.Source = slices.Clone(r.Source)
				over -= len(r.Source[at]) + len(" | ")
				r.Source[at], took = "", true
			}
		}
	}
	names = func(res *Relations) {
		for i := range res.Groups {
			names(&res.Groups[i])
		}
		for i := range res.Rows {
			if len(res.Rows[i].holder) > len("(module)") {
				res.Rows[i].holder, took = "", true
			}
		}
	}
	lines(&res)
	if !took {
		names(&res)
	}
	return res, took
}
