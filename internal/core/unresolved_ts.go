package core

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/FreePeak/LeanKG/internal/graph"
	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/store"
)

// The TypeScript and JavaScript counterpart of unresolved.go. The files are read
// and resolved again with the indexer's own resolver (index.TSScan); a use that
// resolves to a target and has no edge, or that the resolver cannot tell and
// that spells a target's name, is listed. Only then is an answer complete.

// scriptScan is the scan of the indexed script files.
func (e *Engine) scriptScan(ctx context.Context) (*index.TSScan, []string, error) {
	records, err := e.st.Files(ctx)
	if err != nil {
		return nil, nil, err
	}
	var files []string
	for _, f := range records {
		if index.IsScriptPath(f.Path) {
			files = append(files, f.Path)
		}
	}
	slices.Sort(files)
	if e.projectDir == "" {
		return nil, files, nil
	}
	return index.NewTSScan(e.projectDir, files), files, nil
}

// scriptTargets reports whether targets are script elements.
func scriptTargets(targets []string) bool {
	return len(targets) > 0 && !slices.ContainsFunc(targets, func(qn string) bool { return !index.IsScriptPath(fileOfQN(qn)) })
}

// scriptCallers is the sites that may use one of targets.
func (e *Engine) scriptCallers(ctx context.Context, targets []string) (unresolvedSites, error) {
	var out unresolvedSites
	reads := e.graphReads()
	scan, files, err := e.scriptScan(ctx)
	if err != nil || scan == nil {
		out.Unverified = true
		return out, err
	}
	wanted, names := map[string]bool{}, map[string]bool{}
	methods := map[string]bool{} // names a property read may reach
	all := false                 // a target is used under another name somewhere
	for _, qn := range targets {
		el, ok, err := elementByQN(ctx, reads, qn)
		if err != nil {
			return out, err
		}
		if !ok || el.ElementType == "module" {
			continue // nothing uses a file's top level
		}
		wanted[qn], names[el.Name] = true, true
		methods[el.Name] = methods[el.Name] || el.ElementType == "method"
		all = all || scan.Aliased(el.FilePath, el.Name)
	}
	if len(wanted) == 0 {
		return out, nil
	}
	attributed := map[useKey]bool{}
	if err := eachSite(ctx, reads, targets, true, func(s graph.Site) {
		attributed[useKey{file: s.File, line: s.Line}] = true
	}); err != nil {
		return out, err
	}
	found := map[string]bool{}
	for pass := 0; pass < 2; pass++ {
		for _, file := range files {
			if err := ctx.Err(); err != nil {
				return out, err
			}
			if !all && !e.spells(file, names) {
				continue
			}
			uses, ok := scan.Uses(file)
			if !ok {
				out.Unverified = true
				continue
			}
			for _, u := range uses {
				// An unknown "x.name" that is only read can hand on a method, not a
				// plain function: whoever put that one on x named it there.
				open := u.Open && names[u.Name] && (!u.Member || u.Call || methods[u.Name])
				hit := wanted[u.Target] && u.Source != u.Target || open
				if hit && !attributed[useKey{file: file, line: u.Line}] {
					found[fmt.Sprintf("%s:%d", file, u.Line)] = true
				}
				// A file that renames a target: its users need not spell it.
				all = all || wanted[u.Target] && scan.Aliased(file, fileName(u.Target))
			}
		}
		if !all {
			break
		}
	}
	return listSites(out, found), nil
}

func fileName(qn string) string {
	return qn[strings.LastIndexAny(qn, ".:")+1:]
}

// spells reports whether file holds one of names.
func (e *Engine) spells(file string, names map[string]bool) bool {
	src, ok := e.readProjectFile(file)
	if !ok {
		return true // let the scan report it
	}
	for n := range names {
		if strings.Contains(src, n) {
			return true
		}
	}
	return false
}

// readProjectFile reads an indexed file of the project.
func (e *Engine) readProjectFile(file string) (string, bool) {
	if !filepath.IsLocal(filepath.FromSlash(file)) {
		return "", false
	}
	src, err := os.ReadFile(filepath.Join(e.projectDir, filepath.FromSlash(file)))
	return string(src), err == nil
}

// scriptCallees is the calls inside seed that may reach a function of the
// project and have no edge.
func (e *Engine) scriptCallees(ctx context.Context, seed store.Element) (unresolvedSites, error) {
	var out unresolvedSites
	scan, _, err := e.scriptScan(ctx)
	if err != nil || scan == nil {
		out.Unverified = true
		return out, err
	}
	attributed := map[int]bool{}
	edged := map[string]bool{}
	if err := eachSite(ctx, e.graphReads(), []string{seed.QualifiedName}, false, func(s graph.Site) {
		attributed[s.Line], edged[s.QN] = true, true
	}); err != nil {
		return out, err
	}
	els, err := e.st.Elements(ctx)
	if err != nil {
		return out, err
	}
	callable, methods := map[string]bool{}, map[string]bool{}
	for _, el := range els {
		if index.IsScriptPath(el.FilePath) && (el.ElementType == "function" || el.ElementType == "method" || el.ElementType == "class") {
			callable[el.Name] = true
			methods[el.Name] = methods[el.Name] || el.ElementType == "method"
		}
	}
	uses, ok := scan.Uses(seed.FilePath)
	if !ok {
		out.Unverified = true
		return out, nil
	}
	found := map[string]bool{}
	for _, u := range uses {
		if u.Line < seed.LineStart || u.Line > seed.LineEnd {
			continue
		}
		// A call inside a function nested in seed is that function's edge: listed,
		// so the answer for seed does not pass as complete without it.
		missing := u.Target != "" && u.Target != seed.QualifiedName && !edged[u.Target] &&
			(u.Source == seed.QualifiedName || u.Call)
		open := u.Open && callable[u.Name] && (u.Call || u.Member && methods[u.Name]) && !attributed[u.Line]
		if missing || open {
			found[fmt.Sprintf("%s:%d", seed.FilePath, u.Line)] = true
		}
	}
	return listSites(out, found), nil
}

// listSites orders found, production files first, and caps what is listed.
func listSites(out unresolvedSites, found map[string]bool) unresolvedSites {
	for site := range found {
		out.Sites = append(out.Sites, site)
	}
	slices.SortFunc(out.Sites, func(a, b string) int {
		fa, la := splitSite(a)
		fb, lb := splitSite(b)
		return cmp.Or(boolCompare(isTestPath(fa), isTestPath(fb)), cmp.Compare(fa, fb), cmp.Compare(la, lb))
	})
	out.Total = len(out.Sites)
	out.Sites = out.Sites[:min(out.Total, possibleShown)]
	return out
}
