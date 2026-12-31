package index

import (
	"context"
	"go/parser"
	"go/token"
	"slices"

	"github.com/FreePeak/LeanKG/internal/gitobj"
)

// An import without a written name is used under the name of the package clause
// of the package it names, which one file does not show. A run knows the files
// of its packages, so it says the name to the extractor through the context.

type importNameKey struct{}

// importNames is the context value: cx with the reader of its files.
type importNames struct {
	cx    *crossIndex
	cands map[string][]candidate
	rd    *gitobj.Reader
	seen  map[string][]string // directory -> ImportableClause of its files
}

// importNamer is what the run of ctx knows of the names of the imports of the
// file rel, nil where it knows none.
func importNamer(ctx context.Context, rel string) func(string) string {
	n, ok := ctx.Value(importNameKey{}).(*importNames)
	if !ok {
		return nil
	}
	return func(imp string) string { return n.name(imp, dirOf(rel)) }
}

// name is the one package name of what imp names to a file of the directory
// from, "" for a package outside the run, or one whose files give several names.
func (n *importNames) name(imp, from string) string {
	var names []string
	for _, d := range n.cx.lookupDirs(imp, from) {
		names = append(names, n.clauses(d)...)
	}
	slices.Sort(names)
	if names = slices.Compact(names); len(names) == 1 {
		return names[0]
	}
	return ""
}

func (n *importNames) clauses(dir string) []string {
	names, ok := n.seen[dir]
	if ok {
		return names
	}
	for _, c := range n.cands[dir] {
		if c.lang != "go" || isTestFile(c.rel) {
			continue
		}
		src, err := c.content(n.rd)
		if err != nil {
			continue // the directory loop reports it
		}
		if name := ImportableClause(c.rel, src); name != "" {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	names = slices.Compact(names)
	n.seen[dir] = names
	return names
}

// ImportableClause is the name that the package clause of the Go file gives to
// those who import its directory, "" where it gives none: a file no build takes,
// a command, documentation, or a clause that does not parse.
func ImportableClause(file string, src []byte) string {
	if NoBuildTakes(file, src) {
		return ""
	}
	f, err := parser.ParseFile(token.NewFileSet(), file, src, parser.PackageClauseOnly)
	if err != nil {
		return ""
	}
	if name := f.Name.Name; name != "main" && name != "documentation" {
		return name
	}
	return ""
}
