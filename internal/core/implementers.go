package core

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"slices"
	"strings"

	"github.com/FreePeak/LeanKG/internal/graph"
	"github.com/FreePeak/LeanKG/internal/store"
)

// The index links an implementer only when a caller dispatches to it, and it
// links none past its candidate cap. implementers reads the method sets
// instead, so an interface lists its implementers whoever calls them.
//
// Method names are compared, not signatures. A type that embeds another in a
// struct gets its methods.

// elementByQN is the element whose qualified name is exactly qn.
func elementByQN(ctx context.Context, st store.ElementReader, qn string) (store.Element, bool, error) {
	els, err := st.FindExact(ctx, qn)
	if err != nil {
		return store.Element{}, false, err
	}
	el, ok := graph.ExactQN(els, qn)
	return el, ok, nil
}

// receiverOf is the directory and receiver type of a method element:
// "d/f.go::T.M" -> ("d", "T"). ok is false for a plain function.
func receiverOf(qn string) (dir, owner string, ok bool) {
	file, sym, _ := strings.Cut(qn, "::")
	owner, _, ok = strings.Cut(sym, ".")
	return path.Dir(file), owner, ok
}

// implementers answers for el, a Go interface type or one of its method specs:
// for a spec the implementing methods of that name, for a type the
// implementing types, sorted by qualified name. It is empty for anything else.
// loose reports that the set may hold types that do not implement: a
// one-method interface matches on that one name, and the methods of an
// embedded interface are not required.
func (e *Engine) implementers(ctx context.Context, el store.Element) (out []store.Element, loose bool, err error) {
	ifaceQN := el.QualifiedName
	if graph.IsInterfaceSpec(el) {
		ifaceQN = el.ParentQualified
	}
	if el.Language != "go" || (!graph.IsInterfaceSpec(el) && el.ElementType != "type") {
		return nil, false, nil
	}
	inFile, err := e.st.ElementsInFile(ctx, el.FilePath)
	if err != nil {
		return nil, false, err
	}
	var need []string
	var iface store.Element
	for _, c := range inFile {
		if c.QualifiedName == ifaceQN {
			iface = c
		}
		if c.ParentQualified == ifaceQN && graph.IsInterfaceSpec(c) {
			need = append(need, c.Name)
		}
	}
	if len(need) == 0 {
		return nil, false, nil
	}
	name := need[0]
	if graph.IsInterfaceSpec(el) {
		name = el.Name
	}
	types, err := e.st.GoTypes(ctx)
	if err != nil {
		return nil, false, err
	}
	embedders := typeEmbedders(types)
	// receivers holds, per receiver ("dir owner"), the method named name it
	// declares or gets by embedding. A spec counts for a struct that embeds its
	// interface.
	receivers := func(name string) (map[string]store.Element, error) {
		els, err := e.st.FindExact(ctx, name)
		if err != nil {
			return nil, err
		}
		got := map[string]store.Element{}
		var queue []string
		for _, m := range els {
			if m.Name != name || m.Language != "go" || m.ElementType != "method" {
				continue
			}
			if dir, owner, ok := receiverOf(m.QualifiedName); ok {
				got[dir+" "+owner] = m
				queue = append(queue, dir+" "+owner)
			}
		}
		for i := 0; i < len(queue); i++ {
			for _, t := range embedders(queue[i]) {
				if _, own := got[t]; !own {
					got[t] = got[queue[i]]
					queue = append(queue, t)
				}
			}
		}
		return got, nil
	}
	found, err := receivers(name)
	if err != nil {
		return nil, false, err
	}
	for _, n := range need {
		if n == name || len(found) == 0 {
			continue
		}
		have, err := receivers(n)
		if err != nil {
			return nil, false, err
		}
		for k := range found {
			if _, ok := have[k]; !ok {
				delete(found, k)
			}
		}
	}
	for k, m := range found {
		dir, owner, _ := strings.Cut(k, " ")
		if graph.IsInterfaceSpec(m) {
			// An interface is not its own implementer; a struct that embeds
			// one implements it with no method of its own to list.
			if _, declaredOn, _ := receiverOf(m.QualifiedName); declaredOn == owner || graph.IsInterfaceSpec(el) {
				continue
			}
		}
		if !graph.IsInterfaceSpec(el) {
			t, ok, err := e.typeNamed(ctx, dir, owner)
			if err != nil {
				return nil, false, err
			}
			if !ok {
				continue
			}
			m = t
		}
		out = append(out, m)
	}
	slices.SortFunc(out, func(a, b store.Element) int { return strings.Compare(a.QualifiedName, b.QualifiedName) })
	out = slices.CompactFunc(out, func(a, b store.Element) bool { return a.QualifiedName == b.QualifiedName })
	return out, len(need) == 1 || embedsInterface(iface.Content), nil
}

// typeEmbedders answers, for a type ("dir name"), which types have a struct
// that embeds it, read from the Go type declarations in types. A qualified
// embedded type matches every directory named like its qualifier. A
// declaration is parsed only when it spells a name that is asked for.
func typeEmbedders(types []store.Element) func(key string) []string {
	dirsNamed := map[string][]string{}
	seen := map[string]bool{}
	for _, el := range types {
		if d := path.Dir(el.FilePath); !seen[d] {
			seen[d] = true
			dirsNamed[path.Base(d)] = append(dirsNamed[path.Base(d)], d)
		}
	}
	parsed := map[int][]string{}
	answers := map[string][]string{}
	return func(key string) []string {
		if out, ok := answers[key]; ok {
			return out
		}
		wantDir, want, _ := strings.Cut(key, " ")
		var out []string
		for i, el := range types {
			if !strings.Contains(el.Content, want) || !strings.Contains(el.Content, "struct") {
				continue
			}
			embedded, ok := parsed[i]
			if !ok {
				embedded = embeddedTypes(el.Content)
				parsed[i] = embedded
			}
			dir := path.Dir(el.FilePath)
			for _, emb := range embedded {
				dirs, name := []string{dir}, emb
				if pkg, n, ok := strings.Cut(emb, "."); ok {
					dirs, name = dirsNamed[pkg], n
				}
				if name == want && slices.Contains(dirs, wantDir) {
					out = append(out, dir+" "+el.Name)
				}
			}
		}
		answers[key] = out
		return out
	}
}

// embeddedTypes is the types a struct declaration embeds, as "T" or "pkg.T".
// src is one type declaration, with or without its "type" keyword.
func embeddedTypes(src string) []string {
	f, err := parser.ParseFile(token.NewFileSet(), "", "package p\n"+src, parser.SkipObjectResolution)
	if err != nil {
		if f, err = parser.ParseFile(token.NewFileSet(), "", "package p\ntype "+src, parser.SkipObjectResolution); err != nil {
			return nil
		}
	}
	var out []string
	ast.Inspect(f, func(n ast.Node) bool {
		ts, ok := n.(*ast.TypeSpec)
		if !ok {
			return true
		}
		st, ok := ts.Type.(*ast.StructType)
		if !ok {
			return false
		}
		for _, field := range st.Fields.List {
			if len(field.Names) > 0 {
				continue
			}
			t := field.Type
			if star, ok := t.(*ast.StarExpr); ok {
				t = star.X
			}
			if ix, ok := t.(*ast.IndexExpr); ok {
				t = ix.X
			}
			switch x := t.(type) {
			case *ast.Ident:
				out = append(out, x.Name)
			case *ast.SelectorExpr:
				if base, ok := x.X.(*ast.Ident); ok {
					out = append(out, base.Name+"."+x.Sel.Name)
				}
			}
		}
		return false
	})
	return out
}

// typeNamed is the type element called name declared in directory dir.
func (e *Engine) typeNamed(ctx context.Context, dir, name string) (store.Element, bool, error) {
	els, err := e.st.FindExact(ctx, name)
	if err != nil {
		return store.Element{}, false, err
	}
	for _, t := range els {
		if t.Name == name && t.ElementType == "type" && path.Dir(t.FilePath) == dir {
			return t, true, nil
		}
	}
	return store.Element{}, false, nil
}

// embedsInterface reports whether the interface declared by src embeds another.
// Source that does not parse counts as embedding: the set is then not exact.
func embedsInterface(src string) bool {
	f, err := parser.ParseFile(token.NewFileSet(), "", "package p\n"+src, parser.SkipObjectResolution)
	if err != nil {
		return true
	}
	embeds := false
	ast.Inspect(f, func(n ast.Node) bool {
		if it, ok := n.(*ast.InterfaceType); ok {
			for _, m := range it.Methods.List {
				embeds = embeds || len(m.Names) == 0
			}
			return false
		}
		return true
	})
	return embeds
}

// siteDoubt says why a call edge is not certain, or "" when it is. Go edges at
// dispatch confidence may reach another implementation at run time, unless the
// edge is the static call of the interface method itself (spec). Other
// languages link calls by name below 0.8.
func siteDoubt(file string, conf float64, spec bool) string {
	if strings.HasSuffix(file, ".go") {
		if !spec && conf <= goDispatchConfidence {
			return doubtInterface
		}
		return ""
	}
	if conf < nameMatchConfidence {
		return doubtName
	}
	return ""
}

const (
	// goDispatchConfidence is the confidence of the index's interface edges
	// (internal/index/crosspkg.go dispatchConf).
	goDispatchConfidence = 0.3
	// nameMatchConfidence is the lowest confidence of a non-Go edge that was not
	// read from a name alone.
	nameMatchConfidence = 0.8

	doubtInterface = "iface"
	doubtName      = "name"
)
