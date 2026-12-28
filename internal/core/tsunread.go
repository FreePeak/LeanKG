package core

import (
	"context"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/jsts"
)

// Of the script files a bounded question did not read, most cannot name what is
// asked: the name is no code there, or the file has no import path to it. Their
// tokens and import lines tell, without the cost of analysing them.

// importGraph is who imports which script file.
type importGraph struct {
	importers map[string][]importLine // by the file imported
	passes    map[string]bool         // files that may export what they import
	// Files with an import that may be of the project and names no file: they
	// may import anything.
	lost []string
}

type importLine struct{ from, spec string }

type narrower struct {
	ctx    context.Context
	scan   *index.TSScan
	files  []string
	read   func(file string) string
	graph  *importGraph
	code   map[string]loadedCode
	reachs map[string]map[string]bool // by declaration; nil: any file
}

type loadedCode struct {
	jsts.Code
	ok, component bool
	src           string
}

func (n *narrower) tokens(file string) loadedCode {
	l, ok := n.code[file]
	if !ok {
		l.src = n.read(file)
		l.Code, l.ok = jsts.ReadCode(l.src, path.Ext(file) != ".ts")
		l.component = strings.Contains(l.src, "@Component")
		n.code[file] = l
	}
	return l
}

func (n *narrower) imports() *importGraph {
	if n.graph != nil {
		return n.graph
	}
	type found struct {
		specs  []string
		passes bool
	}
	all := make([]found, len(n.files))
	sideBySide(n.ctx, len(n.files), func(i int) {
		all[i].specs, all[i].passes = jsts.Specifiers([]byte(n.read(n.files[i])))
	})
	g := &importGraph{importers: map[string][]importLine{}, passes: map[string]bool{}}
	for i, file := range n.files {
		g.passes[file] = all[i].passes
		lost := false
		for _, spec := range all[i].specs {
			to, internal := n.scan.Locate(file, spec)
			switch {
			case to != "":
				g.importers[to] = append(g.importers[to], importLine{file, spec})
			case internal:
				lost = true
			}
		}
		if lost {
			g.lost = append(g.lost, file)
		}
	}
	n.graph = g
	return g
}

// reach is the files that can name the declaration name of the file decl, nil
// when code without an import of it may: it is global, a member, or passed on
// as a value by a file that can name it.
func (n *narrower) reach(decl, qn, name string, onlyType bool) map[string]bool {
	if reach, ok := n.reachs[qn]; ok {
		return reach
	}
	n.reachs[qn] = nil
	own := n.tokens(decl)
	keyword, exported := own.Declared(name)
	if !own.ok || keyword == "" || keyword == "namespace" || n.scan.Global(decl) || n.scan.Member(decl, qn) ||
		strings.Contains(own.src, "namespace ") {
		return nil
	}
	// A type is no value: nothing can hold it.
	value := !onlyType || keyword == "enum"
	reach := map[string]bool{decl: true}
	if !exported {
		if !value || !own.PassedOn(name, false) {
			n.reachs[qn] = reach
			return reach
		}
		return nil
	}
	g := n.imports()
	modules := []string{decl}
	for i := 0; i < len(modules); i++ {
		for _, by := range g.importers[modules[i]] {
			if g.passes[by.from] && !slices.Contains(modules, by.from) {
				modules = append(modules, by.from)
			}
		}
	}
	// namespaces are the names under which a whole module is held.
	namespaces := map[string]bool{}
	var lazy []importLine
	for _, m := range modules {
		reach[m] = true
		for _, by := range g.importers[m] {
			reach[by.from] = true
			lazy = append(lazy, by)
		}
	}
	for _, file := range g.lost {
		reach[file] = true
	}
	if value {
		for _, by := range lazy {
			c := n.tokens(by.from)
			if !c.ok || c.HandsOnLazy(by.spec) {
				return nil
			}
			for _, ns := range c.Namespaces(by.spec) {
				namespaces[ns] = true
			}
		}
		for _, file := range slices.Sorted(maps.Keys(reach)) {
			c := n.tokens(file)
			if !c.ok || c.PassedOn(name, false) {
				return nil
			}
			for ns := range namespaces {
				if c.PassedOn(ns, true) {
					return nil
				}
			}
		}
	}
	n.reachs[qn] = reach
	return reach
}

// couldName is the files of left that can name a target of a, each with the
// lines where it does; a file that was not read as what it is has no lines.
func (a *scriptAsk) couldName(n *narrower, left []string) (kept []string, lines map[string][]int) {
	lines = map[string][]int{}
	// Which of the names a file may use, by the targets that have them.
	type limit struct {
		anywhere bool
		in       []map[string]bool
	}
	limits := map[string]*limit{}
	for _, t := range a.decls {
		l := limits[t.name]
		if l == nil {
			l = &limit{}
			limits[t.name] = l
		}
		if reach := a.reachOf(n, t); reach != nil {
			l.in = append(l.in, reach)
		} else {
			l.anywhere = true
		}
	}
	for _, file := range left {
		c := n.tokens(file)
		if !c.ok {
			kept = append(kept, file)
			continue
		}
		names := map[string]bool{}
		for name := range a.names {
			// A name that is no target's own was given by an export or a store.
			l := limits[name]
			if l == nil || l.anywhere || slices.ContainsFunc(l.in, func(in map[string]bool) bool { return in[file] }) {
				names[name] = true
			}
		}
		at := c.Mentions(names)
		if c.component {
			for _, u := range templateUses(c.src, names) {
				at = append(at, u.Line)
			}
		}
		if len(at) > 0 {
			kept, lines[file] = append(kept, file), at
		}
	}
	return kept, lines
}

func (a *scriptAsk) reachOf(n *narrower, t declared) map[string]bool {
	if t.method {
		return nil
	}
	return n.reach(t.file, t.qn, t.name, t.onlyType)
}
