package core

import (
	"context"
	"fmt"
	"go/ast"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/FreePeak/LeanKG/internal/graph"
	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/store"
)

// The index links an implementer only when a caller dispatches to it, and it
// links none past its candidate cap. implementers reads the method sets
// instead, so an interface lists its implementers whoever calls them.
//
// A type implements the interface when it holds every method of it, embedded
// interfaces included, with the same parameter and result types; a pointer and
// a value receiver both count. See gomethods.go.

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

// namedUnread is the types with an unindexed embedded type a note names.
const namedUnread = 3

// goImplementers is what implements a Go interface or a method of one, or what
// says it implements a TypeScript type or class (scriptImplementers).
type goImplementers struct {
	list   []store.Element // by qualified name
	unsure map[string]bool // of list, those the index cannot tell
	// extends is, of list, the classes that extend the class asked about.
	extends map[string]bool
	// every says the interface has no method, so every type implements it.
	every bool
	// note says why the list is empty or may miss; open that it may miss.
	note string
	open bool
}

// unverified reports that the list is not known to be whole and right.
func (g goImplementers) unverified() bool { return g.open || len(g.unsure) > 0 }

// implementers answers for el, a Go interface type or one of its method specs:
// for a spec the implementing methods of that name, for a type the implementing
// types. An alias and a definition from another interface are followed. It is
// empty for anything else.
func (e *Engine) implementers(ctx context.Context, el store.Element) (goImplementers, error) {
	var out goImplementers
	if isScriptType(el) {
		return e.scriptImplementers(ctx, el)
	}
	spec := graph.IsInterfaceSpec(el)
	if el.Language != "go" || (!spec && el.ElementType != "type") {
		return out, nil
	}
	g, err := e.newGoSet(ctx)
	if err != nil {
		return out, err
	}
	iface := el
	if spec {
		_, owner, _ := receiverOf(el.QualifiedName)
		var ok bool
		if iface, ok = g.declaredIn(el.FilePath, owner); !ok {
			return out, g.err
		}
	}
	set := goMethodSet{methods: map[string]goSig{}}
	if !g.typeSet(iface, &set, map[string]bool{}) {
		return out, g.err
	}
	name := iface.Name
	switch {
	case set.constraint:
		out.note = name + " is a type constraint: implementers by method set are not listed"
		out.open = true
		return out, g.err
	case len(set.methods) == 0 && len(set.open) == 0:
		out.every = true
		out.note = name + " has no method (any): every type implements it, so none is listed"
		return out, g.err
	}
	keys := slices.Sorted(maps.Keys(set.methods))
	types := g.readTypes() // before holders: it learns the aliases
	holders := make([]map[string]*promoted, len(keys))
	partial := map[string]bool{}
	for i, key := range keys {
		holders[i] = g.holders(key)
		for k := range holders[i] {
			partial[k] = true
		}
	}
	listed := map[string]bool{}
candidates:
	for _, k := range slices.Sorted(maps.Keys(partial)) {
		unit, owner, _ := strings.Cut(k, " ")
		verdict := 1
		for i, key := range keys {
			p := holders[i][k]
			if p == nil || p.iface || p.ambiguous {
				continue candidates
			}
			// Two builds may declare a method twice: the best one counts.
			if verdict = min(verdict, g.fit(p, key, set.methods[key])); verdict < 0 {
				continue candidates
			}
		}
		t, ok := g.lookup(unit, owner)
		// A method of a test file adds nothing to a type the build sees.
		if !ok || strings.HasSuffix(unit, testUnit) && g.unit(t.FilePath) != unit {
			continue
		}
		listed[k] = true
		row := t
		if spec {
			at := slices.Index(keys, methodKey(g.unit(iface.FilePath), el.Name))
			if at < 0 {
				continue
			}
			p := holders[at][k]
			i := slices.IndexFunc(p.decls, func(m store.Element) bool { return !graph.IsInterfaceSpec(m) })
			if i < 0 {
				continue
			}
			row = g.built(p.decls[i])
		} else {
			row = g.built(t)
			// An alias of an unnamed struct is walked, as it is embedded under
			// its name, and is no type of its own.
			if ts, ok := g.spec(row); ok && ts.Assign.IsValid() {
				if _, unnamed := ast.Unparen(ts.Type).(*ast.StructType); unnamed {
					continue
				}
			}
			ts, ok := g.spec(t)
			// A type defined as an interface is one, and no implementer.
			if ok {
				if _, is := ts.Type.(*ast.InterfaceType); is {
					continue
				}
			}
		}
		out.list = append(out.list, row)
		// Methods that could not be read may be missing from any of them.
		if verdict == 0 || len(set.open) > 0 {
			if out.unsure == nil {
				out.unsure = map[string]bool{}
			}
			out.unsure[row.QualifiedName] = true
		}
	}
	// Before g.unread is read: the walk over the embedders may set it.
	gaps := g.outsideGaps(types, keys, set, holders, listed)
	var why []string
	why = append(why, set.open...)
	if g.unread != "" {
		out.open = true
		why = append(why, g.unread)
	}
	if note := g.lost.note(); note != "" {
		out.open = true
		why = append(why, note)
	}
	if !out.unverified() && len(gaps) == 0 {
		methods := make([]string, len(keys))
		for i, key := range keys {
			methods[i] = methodName(key)
		}
		line, err := e.vendoredImplementers(ctx, iface, methods, out.list)
		if err != nil {
			return out, err
		}
		if line != "" {
			out.open = true
			why = append(why, line)
		}
	}
	if len(set.open) > 0 {
		out.open = true
		if len(set.methods) == 0 {
			out.note = name + " cannot be read: " + strings.Join(set.open, "; ")
		}
	}
	if len(gaps) > 0 {
		out.open = true
		if n := len(gaps); n > namedUnread {
			gaps = append(gaps[:namedUnread], fmt.Sprintf("%d more", n-namedUnread))
		}
		why = append(why, "not checked, as a type they embed is not indexed: "+strings.Join(gaps, ", "))
	}
	if len(why) > 0 && out.note == "" {
		out.note = "not all of " + name + " is checked: " + strings.Join(why, "; ")
	}
	slices.SortFunc(out.list, func(a, b store.Element) int { return strings.Compare(a.QualifiedName, b.QualifiedName) })
	out.list = slices.CompactFunc(out.list, func(a, b store.Element) bool { return a.QualifiedName == b.QualifiedName })
	return out, g.err
}

// typeEmbedders answers, for a type ("dir name"), which types have a struct
// that embeds it, read from the Go type declarations in types. A qualified
// embedded type matches every directory named like its qualifier. A
// declaration is parsed only when it spells a name that is asked for.
func typeEmbedders(types []store.Element) embedders {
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
	return func(key string) ([]string, error) {
		if out, ok := answers[key]; ok {
			return out, nil
		}
		wantDir, want, _ := strings.Cut(key, " ")
		var out []string
		for i, el := range types {
			if !strings.Contains(el.Content, want) || !strings.Contains(el.Content, "struct") {
				continue
			}
			embedded, ok := parsed[i]
			if !ok {
				embedded = index.EmbeddedTypes(el.Content)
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
		return out, nil
	}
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
