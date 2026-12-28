package core

import (
	"context"
	"strings"
)

// enclosingName is the name of the outermost function or method that qn is
// declared inside, "" for one declared by the module or a class.
func enclosingName(ctx context.Context, reads qnReads, qn string) (string, error) {
	el, ok, err := elementByQN(ctx, reads, qn)
	if err != nil || !ok || el.ElementType == "file" {
		return "", err
	}
	els, err := inFile(ctx, reads.heads, el.FilePath, reads.ElementsInFile)
	if err != nil {
		return "", err
	}
	name, from, to := "", el.LineStart, el.LineEnd
	for _, o := range els {
		// A wider range only: two of one range do not say which holds which.
		if (o.ElementType == "function" || o.ElementType == "method") &&
			o.LineStart <= from && to <= o.LineEnd && (o.LineStart < from || to < o.LineEnd) {
			from, to = o.LineStart, o.LineEnd
			name = strings.TrimPrefix(o.QualifiedName, el.FilePath+"::")
		}
	}
	return name, nil
}

// enclosingNames is enclosingName of those of qns that have one.
func (e *Engine) enclosingNames(ctx context.Context, qns []string) (map[string]string, error) {
	reads, out := e.graphReads(), map[string]string{}
	for _, qn := range qns {
		name, err := enclosingName(ctx, reads, qn)
		if err != nil {
			return nil, err
		}
		if name != "" {
			out[qn] = name
		}
	}
	return out, nil
}

// nameRows gives the rows of a callers or impact answer the names they are
// listed under: "outer > inner" for a function declared inside another.
func (e *Engine) nameRows(ctx context.Context, verb string, res *Relations) error {
	for i := range res.Groups {
		if err := e.nameRows(ctx, verb, &res.Groups[i]); err != nil {
			return err
		}
	}
	if verb != "callers" && verb != "impact" {
		return nil
	}
	reads := e.graphReads()
	for i := range res.Rows {
		r := &res.Rows[i]
		outer, err := enclosingName(ctx, reads, r.Symbol)
		if err != nil {
			return err
		}
		if outer != "" {
			r.Symbol = r.File + "::" + outer + " > " + strings.TrimPrefix(r.Symbol, r.File+"::")
		}
	}
	return nil
}
