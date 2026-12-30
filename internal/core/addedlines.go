package core

import (
	"context"
	"maps"
	"slices"
)

// A row whose line the smallest element around it does not hold gets that line
// from a larger element, or from the file, and a row on a member whose text
// stops at its declaration gets the declaration. It is added text: a size limit
// takes it back before it takes a row.

// addedLines is the rows of one structured answer that hold an added line, each
// with the row as it is without.
type addedLines map[string]string

type addedKey struct{}

// without is out with none of the added lines.
func (a addedLines) without(out map[string]any) map[string]any {
	out = maps.Clone(out)
	for key, v := range out {
		if rows, ok := v.([]string); ok {
			rows = slices.Clone(rows)
			for i, row := range rows {
				if bare, ok := a[row]; ok {
					rows[i] = bare
				}
			}
			out[key] = rows
		}
	}
	return out
}

// withLine is row with the source at file:line behind it. unheld, when given,
// reads a line that no element's text holds.
func (r qnReads) withLine(ctx context.Context, row, file string, line int, unheld func(string, int) (string, error)) (string, error) {
	el, added, err := r.holder(ctx, file, line)
	src := SourceLine(el, line)
	if err == nil && src == "" && unheld != nil {
		src, err = unheld(file, line)
		added = true
	}
	if err != nil || src == "" {
		return row, err
	}
	full := row + " | " + src
	if rows, ok := ctx.Value(addedKey{}).(addedLines); ok && added {
		rows[full] = row
	}
	return full, nil
}

// unheldLines is line n of file for such a row, "" where the file no longer has
// the lines the index read or cannot be read.
func (e *Engine) unheldLines(ctx context.Context) func(file string, n int) (string, error) {
	var indexed func(string) bool
	read := e.sourceLines()
	return func(file string, n int) (string, error) {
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
