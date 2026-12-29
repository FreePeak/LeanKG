package core

import (
	"context"
	"path"
	"slices"
	"strings"

	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/jsts"
	"github.com/FreePeak/LeanKG/internal/store"
)

// structuralNote is what a whole list of the implementers of a TypeScript
// interface leaves out: it is whole for what is declared only.
const structuralNote = "TypeScript is structural: only declared implements are listed"

// isScriptType reports that el is what a TypeScript class can say it implements.
func isScriptType(el store.Element) bool {
	return (el.ElementType == "type" || el.ElementType == "class") && index.IsScriptPath(el.FilePath)
}

// isScriptHead is isScriptType, also for the symbol that a type shares with a
// value of its name.
func (e *Engine) isScriptHead(el store.Element) bool {
	if isScriptType(el) || el.ElementType != "constant" || !index.IsScriptPath(el.FilePath) || e.projectDir == "" {
		return isScriptType(el)
	}
	words := e.words()
	defer words.Save()
	src, _, err := words.Read(el.FilePath, nil)
	if err != nil {
		// Looked for as a head, so that the walk says the file was not read.
		return refused(err)
	}
	h, _ := jsts.ReadHeritage(string(src), path.Ext(el.FilePath) != ".ts")
	return sharesType(h, el)
}

// scriptImplementers lists the classes that say they implement seed: themselves,
// through an interface or alias that extends it, or through a base class. For a
// class seed, those that extend it are listed too.
func (e *Engine) scriptImplementers(ctx context.Context, seed store.Element) (goImplementers, error) {
	out := goImplementers{extends: map[string]bool{}}
	reads := e.graphReads()
	seen := map[string]bool{seed.QualifiedName: true}
	// under marks the classes reached by "extends" alone from a class seed.
	under := map[string]bool{seed.QualifiedName: seed.ElementType == "class"}
	for next := []string{seed.QualifiedName}; len(next) > 0; {
		qn := next[0]
		next = next[1:]
		rels, err := reads.Incoming(ctx, qn)
		if err != nil {
			return out, err
		}
		for _, r := range rels {
			if r.RelType != relImplements && r.RelType != relInherits || seen[r.Source] {
				continue
			}
			el, ok, err := elementByQN(ctx, reads, r.Source)
			if err != nil {
				return out, err
			}
			if !ok || !isScriptType(el) {
				continue
			}
			seen[el.QualifiedName], next = true, append(next, el.QualifiedName)
			under[el.QualifiedName] = r.RelType == relInherits && under[qn]
			if el.ElementType == "class" {
				out.list = append(out.list, el)
				out.extends[el.QualifiedName] = under[el.QualifiedName]
			}
		}
	}
	slices.SortFunc(out.list, func(a, b store.Element) int { return strings.Compare(a.QualifiedName, b.QualifiedName) })
	return out, nil
}
