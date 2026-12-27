package index

// GoUse is one use of a name that needs resolving: a bare identifier, an
// imported alias.Name (Import is its path) or an x.Name on a value (Method).
type GoUse struct {
	Name   string
	Import string
	Method bool
	Call   bool // a call site, not a value use
	Line   int
}

// GoUses reads a Go file's uses as the indexer seeds them, so a reader can tell
// which of them made no edge.
func GoUses(src []byte) ([]GoUse, error) {
	_, seeds, imports, bare, _, _, err := goDefinitions(src)
	if err != nil {
		return nil, err
	}
	var out []GoUse
	for _, list := range append(seeds, bare.uses) {
		for _, s := range list {
			out = append(out, GoUse{Name: s.Name, Import: imports[s.Alias], Method: s.Kind == "method", Call: s.Call, Line: s.Line})
		}
	}
	return out, nil
}
