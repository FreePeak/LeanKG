package core

import (
	"context"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/FreePeak/LeanKG/internal/graph"
	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/store"
)

// runs reports whether an element of this type is something a call runs.
func runs(elementType string) bool {
	return elementType == "function" || elementType == "method" || elementType == "constructor"
}

// nameCallers is the sites that may call one of targets, all Java, Kotlin,
// Swift, Objective-C or Dart, and that no edge accounts for. No receiver is
// typed here, so a site is found by the name alone, in every indexed file whose
// language can call the target, and the answer is never complete.
func (e *Engine) nameCallers(ctx context.Context, targets []string, named []store.Element, keep func(string) bool) (unresolvedSites, error) {
	out := unresolvedSites{Unverified: true}
	if e.projectDir == "" {
		return out, nil
	}
	wanted := map[string][]index.CalledName{} // by language family
	for _, el := range named {
		family := index.NameFamily(el.FilePath)
		if n := e.calledName(el); !slices.Contains(wanted[family], n) {
			wanted[family] = append(wanted[family], n)
		}
	}
	var lost notRead
	found, err := e.unboundSites(ctx, targets,
		func(file string) bool { return wanted[index.NameFamily(file)] != nil && keep(file) },
		func(file string, src []byte) []int { return index.CallLines(file, src, wanted[index.NameFamily(file)]) }, &lost)
	if err != nil {
		return out, err
	}
	out = e.listSites(out, found)
	// The files left out of the index may call them too.
	var left []string
	for family, names := range wanted {
		spelt := make([]string, len(names))
		for i, n := range names {
			spelt[i], _, _ = strings.Cut(n.Name, ":")
		}
		line, err := e.unsearched(ctx, spelt, func(f string) bool { return index.NameFamily(f) == family && keep(f) })
		if err != nil {
			return out, err
		}
		left = append(left, line)
	}
	slices.Sort(left)
	out.Unsearched = joinLines(left)
	out.notChecked(lost.note())
	return out, nil
}

// calledName is how a call of el spells it.
func (e *Engine) calledName(el store.Element) index.CalledName {
	name := el.Name
	objc := path.Ext(el.FilePath) == ".m" || path.Ext(el.FilePath) == ".mm"
	if !strings.Contains(name, ":") {
		name = name[strings.LastIndexByte(name, '.')+1:]
		// The regex tier keeps only the first part of a selector.
		if objc {
			if decl, err := e.sourceLines()(el.FilePath, el.LineStart); err == nil && strings.Contains(decl, name+":") {
				name += ":"
			}
		}
	}
	// A constructor is called by the name of its type.
	ctor := el.ElementType == "constructor"
	if ctor {
		if _, local, ok := strings.Cut(el.QualifiedName, "::"); ok {
			if owner, _, ok := strings.Cut(local, "."); ok {
				name = owner
			}
		}
	}
	return index.CalledName{Name: name, Constructor: ctor}
}

// unboundSites is the lines, of the indexed files that match, on which lines
// finds a use and no edge to one of targets accounts for it.
func (e *Engine) unboundSites(ctx context.Context, targets []string, match func(file string) bool, lines func(file string, src []byte) []int, lost *notRead) (map[string]string, error) {
	// An edge explains the sites it has lines for, and one without lines those
	// inside the function that holds it.
	reads := e.graphReads()
	attributed := map[useKey]bool{}
	inside := map[string]bool{}
	if err := eachSite(ctx, reads, targets, true, func(s graph.Site) {
		if s.Line > 0 {
			attributed[useKey{file: s.File, line: s.Line}] = true
		} else {
			inside[s.QN] = true
		}
	}); err != nil {
		return nil, err
	}
	type span struct{ from, to int }
	listed := map[string][]span{}
	for qn := range inside {
		el, ok, err := elementByQN(ctx, reads, qn)
		if err != nil {
			return nil, err
		}
		if ok && runs(el.ElementType) {
			listed[el.FilePath] = append(listed[el.FilePath], span{el.LineStart, el.LineEnd})
		}
	}
	records, err := e.st.Files(ctx)
	if err != nil {
		return nil, err
	}
	records = slices.DeleteFunc(records, func(f store.FileRecord) bool {
		return !match(f.Path)
	})
	uses := make([][]int, len(records))
	sideBySide(ctx, len(records), func(i int) {
		file := records[i].Path
		if !filepath.IsLocal(filepath.FromSlash(file)) {
			return
		}
		// A file gone since it was indexed holds no call.
		src, err := e.readFile(file)
		if err == nil {
			uses[i] = lines(file, src)
		}
		lost.add(file, err)
	})
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	found := map[string]string{}
	for i, record := range records {
		file := record.Path
		addSites(found, file, slices.DeleteFunc(uses[i], func(line int) bool {
			return attributed[useKey{file: file, line: line}] ||
				slices.ContainsFunc(listed[file], func(s span) bool { return s.from <= line && line <= s.to })
		}))
	}
	return found, nil
}
