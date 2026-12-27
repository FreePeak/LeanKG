package core

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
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
// keep is the query's scope.
func (e *Engine) scriptCallers(ctx context.Context, targets []string, keep func(string) bool) (unresolvedSites, error) {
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
	// A call of a method's name on a class that its class extends or implements
	// may run it: bases holds those classes by name, anyBase the names for which
	// one could not be named.
	bases, anyBase := map[string]map[string]bool{}, map[string]bool{}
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
		if el.ElementType == "method" {
			classes, unknown := scan.Ancestors(el.FilePath, qn)
			if bases[el.Name] == nil {
				bases[el.Name] = map[string]bool{}
			}
			maps.Copy(bases[el.Name], classes)
			anyBase[el.Name] = anyBase[el.Name] || unknown
		}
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
	found := map[string]string{}
	unread := map[string]bool{} // files that hold a name and were not parsed
	for pass := 0; pass < 2; pass++ {
		for _, file := range files {
			if err := ctx.Err(); err != nil {
				return out, err
			}
			if !keep(file) || !all && !e.spells(file, names) {
				continue
			}
			uses, ok := scan.Uses(file)
			if (!ok || scan.Partial(file)) && e.spells(file, names) {
				unread[file], out.Unverified = true, true
			}
			var sites []int
			for _, u := range uses {
				// An unknown "x.name" that is only read can hand on a method, not a
				// plain function: whoever put that one on x named it there.
				open := u.Open && names[u.Name] && (!u.Member || u.Call || methods[u.Name])
				virtual := u.Member && u.On != "" && (bases[u.Name][u.On] || anyBase[u.Name])
				hit := wanted[u.Target] && u.Source != u.Target || open || virtual
				if hit && !attributed[useKey{file: file, line: u.Line}] {
					sites = append(sites, u.Line)
				}
				// A file that renames a target: its users need not spell it.
				all = all || wanted[u.Target] && scan.Aliased(file, fileName(u.Target))
			}
			e.addSites(found, file, sites)
		}
		if !all {
			break
		}
	}
	out = listSites(out, found)
	out.Unsearched = unreadNote(unread)
	if out.Total > 0 {
		return out, nil
	}
	// As for Go: "complete" also needs the files the index leaves out.
	list := make([]string, 0, len(names))
	for n := range names {
		list = append(list, n)
	}
	slices.Sort(list)
	left, err := e.unsearched(list, func(f string) bool { return index.IsScriptPath(f) && keep(f) })
	left = strings.Replace(left, "too large to index", "not indexed", 1)
	out.Unsearched = strings.TrimPrefix(out.Unsearched+"\n"+left, "\n")
	out.Unsearched = strings.TrimSuffix(out.Unsearched, "\n")
	out.Unverified = out.Unverified || out.Unsearched != ""
	return out, err
}

// unreadNote names the files that were not parsed to their end.
func unreadNote(files map[string]bool) string {
	if len(files) == 0 {
		return ""
	}
	list := slices.Sorted(maps.Keys(files))
	s := "not fully parsed: " + strings.Join(list[:min(len(list), externalShown)], ", ")
	if len(list) > externalShown {
		s += fmt.Sprintf(" +%d more", len(list)-externalShown)
	}
	return s
}

func fileName(qn string) string {
	return qn[strings.LastIndexAny(qn, ".:")+1:]
}

// addSites records the lines of file with their source.
func (e *Engine) addSites(found map[string]string, file string, lines []int) {
	if len(lines) == 0 {
		return
	}
	src, _ := e.readProjectFile(file)
	text := strings.Split(src, "\n")
	for _, n := range lines {
		line := ""
		if n >= 1 && n <= len(text) {
			line = cutSource(text[n-1])
		}
		found[fmt.Sprintf("%s:%d", file, n)] = line
	}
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
	uses, ok := scan.Uses(seed.FilePath)
	if !ok || scan.Partial(seed.FilePath) {
		out.Unverified, out.Unsearched = true, unreadNote(map[string]bool{seed.FilePath: true})
	}
	if !ok {
		return out, nil
	}
	callable := nameCheck(func(name string) (bool, error) {
		els, err := e.st.FindExact(ctx, name)
		n := 0
		for _, el := range els {
			if el.Name != name {
				continue
			}
			n++
			if index.IsScriptPath(el.FilePath) && (el.ElementType == "function" || el.ElementType == "method" || el.ElementType == "class") {
				return true, nil
			}
		}
		// The lookup is capped, so a name that fills it may hide a function.
		return n >= findExactCap, err
	})
	isMethod := nameCheck(func(name string) (bool, error) { return e.st.HasMethod(ctx, name) })
	var sites []int
	calls := &outbound{stdlib: map[string]bool{}, value: map[string]bool{}} // the calls that stay outside
	for _, u := range uses {
		if u.Line >= seed.LineStart && u.Line <= seed.LineEnd {
			calls.leaves(path.Base(seed.FilePath)+":"+strconv.Itoa(u.Line), u)
		}
		if u.Line < seed.LineStart || u.Line > seed.LineEnd {
			continue
		}
		// A call inside a function nested in seed is that function's edge: listed,
		// so the answer for seed does not pass as complete without it.
		missing := u.Target != "" && u.Target != seed.QualifiedName && !edged[u.Target] &&
			(u.Source == seed.QualifiedName || u.Call)
		open := u.Open && !attributed[u.Line] && (u.Call || u.Member && isMethod.of(u.Name)) && callable.of(u.Name)
		if missing || open {
			sites = append(sites, u.Line)
		}
	}
	found := map[string]string{}
	e.addSites(found, seed.FilePath, sites)
	out = listSites(out, found)
	out.Note = calls.note()
	return out, cmp.Or(callable.err, isMethod.err)
}

// leaves records a script call that cannot reach the project, as outbound.
func (o *outbound) leaves(site string, u index.TSUse) {
	switch {
	case u.Builtin || strings.HasPrefix(u.External, "node:") || strings.HasPrefix(u.External, "bun:"):
		o.stdlib[site+" "+u.Name] = true
	case u.External != "":
		if entry := u.External + "." + u.Name + " (" + site + ")"; !slices.Contains(o.external, entry) {
			o.external = append(o.external, entry)
		}
	case u.Value:
		o.value[site] = true
	}
}

// findExactCap is the row limit of store.FindExact.
const findExactCap = 200

// nameAnswers answers one question per name once, keeping the first error.
type nameAnswers struct {
	ask  func(string) (bool, error)
	seen map[string]bool
	err  error
}

func nameCheck(ask func(string) (bool, error)) *nameAnswers {
	return &nameAnswers{ask: ask, seen: map[string]bool{}}
}

func (n *nameAnswers) of(name string) bool {
	found, ok := n.seen[name]
	if !ok {
		var err error
		found, err = n.ask(name)
		n.seen[name], n.err = found, cmp.Or(n.err, err)
	}
	return found
}
