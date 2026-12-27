package index

import (
	"path"
	"strings"
)

// GoUse is one use of a name that needs resolving: a bare identifier, an
// imported alias.Name (Import is its path) or an x.Name on a value (Method).
type GoUse struct {
	Name   string
	Import string
	Method bool
	Call   bool // a call site, not a value use
	Line   int
	// Dynamic is a call through a value the declaration holds (a local, a
	// parameter, a returned function): no name to resolve.
	Dynamic bool
	// RecvImport and RecvType name the type of a method's receiver when the
	// source states it with a package: "net/http" and "Client".
	RecvImport, RecvType string
}

// GoUses reads a Go file's uses as the indexer seeds them, so a reader can tell
// which of them made no edge.
func GoUses(src []byte) ([]GoUse, error) {
	_, seeds, imports, bare, _, _, err := goDefinitions(src)
	if err != nil {
		return nil, err
	}
	var out []GoUse
	for _, list := range append(seeds, bare.uses, bare.dynamic) {
		for _, s := range list {
			u := GoUse{Name: s.Name, Import: imports[s.Alias], Method: s.Kind == "method", Call: s.Call, Line: s.Line, Dynamic: s.Kind == dynamicSeed}
			switch r := s.Recv; {
			case r.Qual != "":
				u.RecvImport = r.Qual
			case r.Ctor == "" && r.Field == "" && r.Method == "" && r.Elem == "":
				u.RecvImport, u.RecvType = r.Type.Path, r.Type.Name
			}
			out = append(out, u)
		}
	}
	return out, nil
}

// dynamicSeed marks a call with no name to resolve; no edge is built from it.
const dynamicSeed = "dynamic"

// RepoImports reports, for the repository at root holding Go files in dirs,
// whether an import path names one of its own packages.
func RepoImports(root string, dirs map[string]bool) (func(imp string) bool, error) {
	mods, err := loadGoModules(root, dirs, nil, nil)
	if err != nil {
		return nil, err
	}
	return func(imp string) bool {
		first, _, _ := strings.Cut(imp, "/")
		for _, m := range mods {
			if imp == m.path || strings.HasPrefix(imp, m.path+"/") {
				return true
			}
			if m.path == "std" && !strings.Contains(first, ".") && dirs[path.Join(m.dir, imp)] {
				return true
			}
		}
		if mods == nil {
			for d := range dirs {
				if strings.HasSuffix(imp, "/"+d) {
					return true
				}
			}
		}
		return false
	}, nil
}
