package core

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"path"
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
	// A target exported under another name is used under that one.
	aliases, err := index.ScriptAliases(ctx, e.st, wanted)
	if err != nil {
		return out, err
	}
	for _, alias := range aliases {
		names[alias] = true
	}
	holds, uses, stored, err := e.scriptUses(ctx, scan, files, keep, names, wanted, attributed)
	if err != nil {
		return out, err
	}
	found := map[string]string{}
	unread := map[string]bool{} // files that hold a name and were not parsed
	given := map[handedTo]bool{}
	positional := "" // the first site that returns a target in an array
	for _, file := range holds {
		ok := uses[file] != nil
		if !ok || scan.Partial(file) {
			unread[file], out.Unverified = true, true
		}
		var sites []int
		for _, u := range uses[file] {
			// An unknown "x.name" that is only read can hand on a method, or a
			// function that was stored under that name somewhere. A plain function
			// nobody stored is not on x.
			open := u.Open && names[u.Name] && (!u.Member || u.Call || methods[u.Name] || stored[u.Name] && !u.Write || u.Under != "")
			virtual := u.Member && u.On != "" && (bases[u.Name][u.On] || anyBase[u.Name])
			hit := wanted[u.Target] && u.Source != u.Target || open || virtual
			if hit && !attributed[useKey{file: file, line: u.Line}] {
				sites = append(sites, u.Line)
			}
			if wanted[u.Target] && u.Into != "" {
				given[handedTo{u.Into, u.Prop}] = true
			}
			if wanted[u.Target] && u.Positional && positional == "" {
				positional = fmt.Sprintf("%s:%d", file, u.Line)
			}
		}
		addSites(found, file, sites)
	}
	if err := e.handedCalls(ctx, scan, given, keep, attributed, found); err != nil {
		return out, err
	}
	out = e.listSites(out, found)
	out.Unsearched = unreadNote(unread)
	if positional != "" {
		out.Unverified = true
		out.Unsearched = strings.TrimPrefix(out.Unsearched+"\nreturned in an array at "+positional+": calls under the reader's names are not listed", "\n")
	}
	if out.Total > 0 {
		return out, nil
	}
	// As for Go: "complete" also needs the files the index leaves out.
	list := make([]string, 0, len(names))
	for n := range names {
		list = append(list, n)
	}
	slices.Sort(list)
	left, err := e.unsearched(ctx, list, func(f string) bool { return index.IsScriptSource(f) && keep(f) })
	left = strings.Replace(left, "too large to index", "not indexed", 1)
	out.Unsearched = strings.TrimPrefix(out.Unsearched+"\n"+left, "\n")
	out.Unsearched = strings.TrimSuffix(out.Unsearched, "\n")
	out.Unverified = out.Unverified || out.Unsearched != ""
	return out, err
}

// handedTo is a definition a value is handed to, and the JSX attribute it is
// handed as, "" for a call argument.
type handedTo struct{ into, prop string }

// handedLimit bounds how many definitions a handed value is followed through.
const handedLimit = 32

// handedCalls adds the sites inside each definition a target is handed to that
// may run it: for an argument the calls of a parameter or local value, for an
// attribute the uses of its name, the calls before the reads. A value handed on
// from there is followed too.
func (e *Engine) handedCalls(ctx context.Context, scan *index.TSScan, given map[handedTo]bool,
	keep func(string) bool, attributed map[useKey]bool, found map[string]string,
) error {
	reads := e.graphReads()
	queue := slices.SortedFunc(maps.Keys(given), func(a, b handedTo) int {
		return cmp.Or(cmp.Compare(a.into, b.into), cmp.Compare(a.prop, b.prop))
	})
	follow := func(to handedTo) {
		if !given[to] {
			given[to] = true
			queue = append(queue, to)
		}
	}
	for i := 0; i < len(queue) && i < handedLimit; i++ {
		to := queue[i]
		el, ok, err := elementByQN(ctx, reads, to.into)
		if err != nil {
			return err
		}
		if !ok || !keep(el.FilePath) {
			continue
		}
		uses, _ := scan.Uses(el.FilePath)
		scan.Forget(el.FilePath)
		var calls, others []int
		for _, u := range uses {
			if u.Line < el.LineStart || u.Line > el.LineEnd {
				continue
			}
			named := to.prop != "" && u.Name == to.prop
			if u.Into != "" && u.Target == "" {
				switch {
				case u.Prop == "..." && to.prop != "":
					follow(handedTo{u.Into, to.prop})
				case named || to.prop == "" && u.Local:
					follow(handedTo{u.Into, u.Prop})
				}
			}
			switch {
			case attributed[useKey{file: el.FilePath, line: u.Line}]:
			// "saved.current()" runs what a ref was last given, "this.worker()"
			// what a constructor was.
			case to.prop == "" && u.Call && (u.Value || u.Open && (u.Name == "current" || u.On == to.into)):
				calls = append(calls, u.Line)
			case !named || !u.Open && !u.Value:
			case u.Call:
				calls = append(calls, u.Line)
			default:
				others = append(others, u.Line)
			}
		}
		if len(calls) == 0 {
			calls = others
		}
		addSites(found, el.FilePath, calls)
	}
	return nil
}

// parseAhead bounds the parsed files that wait for their uses to be read.
const parseAhead = 32

// inOrder runs load for 0 to n-1 side by side and take with each result, in that
// order and one at a time. At most ahead+1 results are loaded and not yet taken.
// It starts no load once ctx ends, and waits for those it has started.
func inOrder[T any](ctx context.Context, n, ahead int, load func(int) T, take func(int, T)) {
	queue := make(chan chan T, ahead)
	go func() {
		defer close(queue)
		for i := 0; i < n && ctx.Err() == nil; i++ {
			done := make(chan T, 1)
			queue <- done
			go func() { done <- load(i) }()
		}
	}()
	i := 0
	for done := range queue {
		take(i, <-done)
		i++
	}
}

// storeRounds bounds how often a function is followed from one property name to
// the next.
const storeRounds = 3

// matters reports whether u can be a site of the answer or give a target another
// name: what it uses is asked, or it spells an asked name on what the resolver
// cannot tell or on a class.
func matters(u index.TSUse, names, wanted map[string]bool) bool {
	return wanted[u.Target] || names[u.Name] && (u.Open || u.On != "")
}

// lateSites is, of the files read, what a name found later would make a site:
// the name and line of an open use, and nothing else of it. Parsing the files
// again instead was half the time of a large project's answer.
type lateSites struct {
	ids   map[string]uint32 // the names seen
	files map[string][]nameLine
}

type nameLine struct{ name, line uint32 }

func newLateSites() *lateSites {
	return &lateSites{ids: map[string]uint32{}, files: map[string][]nameLine{}}
}

// note records the open uses of file under the names not asked yet. A property
// that is only assigned hands on nothing stored under its name.
func (l *lateSites) note(file string, uses []index.TSUse, names map[string]bool) {
	var list []nameLine
	for _, u := range uses {
		if !u.Open || names[u.Name] || u.Member && !u.Call && u.Write && u.Under == "" {
			continue
		}
		id, ok := l.ids[u.Name]
		if !ok {
			id = uint32(len(l.ids))
			l.ids[u.Name] = id
		}
		list = append(list, nameLine{id, uint32(u.Line)})
	}
	if len(list) > 0 {
		l.files[file] = slices.Clone(list)
	}
}

// sites is the recorded uses of file under one of names, as open uses.
func (l *lateSites) sites(file string, names map[string]bool) (out []index.TSUse) {
	sought := map[uint32]string{}
	for name := range names {
		if id, ok := l.ids[name]; ok {
			sought[id] = name
		}
	}
	for _, at := range l.files[file] {
		if name, ok := sought[at.name]; ok {
			out = append(out, index.TSUse{Line: int(at.line), Name: name, Open: true})
		}
	}
	return out
}

// scriptUses reads the uses of the files that spell one of names or hold an edge
// to a target, and keeps those that matter: all of them together are most of a
// large project's memory. A wanted function that one of them stores under a property name
// is searched under that name too, which is added to names and stored. holds is
// the files read; one that could not be read has no entry in uses.
func (e *Engine) scriptUses(ctx context.Context, scan *index.TSScan, files []string, keep func(string) bool,
	names, wanted map[string]bool, attributed map[useKey]bool,
) (holds []string, uses map[string][]index.TSUse, stored map[string]bool, err error) {
	uses, stored = map[string][]index.TSUse{}, map[string]bool{}
	// A use bound by an import may spell no name: "import f from './a'".
	bound := map[string]bool{}
	for k := range attributed {
		bound[k.file] = true
	}
	read := map[string]bool{}
	templates := map[string][]index.TSUse{}
	later := newLateSites()
	// keepUses holds of file what matters under the names known now, copied to
	// its own size: the list it comes from holds every use of the file.
	keepUses := func(file string) {
		if found, ok := scan.Uses(file); ok {
			later.note(file, found, names)
			found = slices.DeleteFunc(append(found, templates[file]...), func(u index.TSUse) bool { return !matters(u, names, wanted) })
			uses[file] = append(make([]index.TSUse, 0, len(found)), found...)
		}
	}
	sets := e.words()
	defer sets.Save()
	search := names
	for round := 0; len(search) > 0 && round < storeRounds; round++ {
		// Reading and parsing are most of the time, so those run side by side.
		var exported []string
		sought := slices.Collect(maps.Keys(search))
		// Files are parsed side by side and taken one at a time, each to be
		// dropped before the next: only parseAhead of them wait, parsed.
		type loaded struct {
			parsed     *index.ParsedScript
			inTemplate []index.TSUse
		}
		var added []string
		// read is not written until every load has run.
		inOrder(ctx, len(files), parseAhead, func(i int) (l loaded) {
			file := files[i]
			if read[file] || !keep(file) {
				return l
			}
			all := bound[file] && round == 0 // parsed whatever it spells
			want := sought
			if all {
				want = nil // read whatever it spells
			}
			data, skip, err := sets.Read(file, want)
			if skip {
				return l
			}
			// A file that cannot be read is kept: the scan reports it.
			if data == nil {
				data = []byte{}
			}
			if src := string(data); err != nil || all || spells(src, search) {
				p := scan.Parse(file, data)
				l.parsed, l.inTemplate = &p, templateUses(src, search)
			}
			return l
		}, func(i int, l loaded) {
			if l.parsed == nil {
				return
			}
			file := files[i]
			added = append(added, file)
			scan.Add(*l.parsed)
			if l.inTemplate != nil {
				templates[file] = l.inTemplate
			}
			keepUses(file)
			for name, target := range scan.Exported(file) {
				if wanted[target] {
					exported = append(exported, name)
				}
			}
			scan.Forget(file)
		})
		if err := ctx.Err(); err != nil {
			return nil, nil, nil, err
		}
		for _, file := range added {
			read[file] = true
		}
		holds = append(holds, added...)
		next := map[string]bool{}
		add := func(name string) {
			if name == "default" { // an import binds a default export
				return
			}
			stored[name] = true
			if !names[name] {
				names[name], next[name] = true, true
			}
		}
		for _, file := range holds {
			for _, u := range uses[file] {
				// Only a value that resolves to a target gives it a new name: from
				// a mere "x.name" the names of half a project would follow.
				if u.Under != "" && wanted[u.Target] {
					add(u.Under)
				}
			}
		}
		for _, name := range exported {
			add(name)
		}
		// What was read before a name was found did not keep its uses under it.
		if len(next) > 0 {
			for _, file := range holds {
				uses[file] = append(uses[file], later.sites(file, next)...)
			}
		}
		search = next
	}
	slices.Sort(holds)
	return holds, uses, stored, nil
}

// templateUses is the lines of an Angular component's inline template that spell
// one of names. The template is a string to the parser, so each may be a call.
func templateUses(src string, names map[string]bool) (out []index.TSUse) {
	if !strings.Contains(src, "@Component") {
		return nil
	}
	const key = "template:"
	for at := 0; ; {
		i := strings.Index(src[at:], key)
		if i < 0 {
			return out
		}
		at += i + len(key)
		text := strings.TrimLeft(src[at:], " \t\r\n")
		if text == "" || !strings.ContainsRune("'\"`", rune(text[0])) {
			continue
		}
		body, _, _ := strings.Cut(text[1:], text[:1])
		line := 1 + strings.Count(src[:len(src)-len(text)], "\n")
		for n, row := range strings.Split(body, "\n") {
			for name := range names {
				if hasWord(row, name) {
					out = append(out, index.TSUse{Line: line + n, Name: name, Open: true, Call: true, Member: true})
				}
			}
		}
	}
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
	return OneLine(s)
}

// addSites records the lines of file; listSites reads the text of those shown.
func addSites(found map[string]string, file string, lines []int) {
	for _, n := range lines {
		found[fmt.Sprintf("%s:%d", file, n)] = ""
	}
}

// spells reports whether src holds one of names as a word. "default", the name
// of every default export, counts only as a property.
func spells(src string, names map[string]bool) bool {
	for name := range names {
		if name == "default" {
			name = ".default"
		}
		if hasWord(src, name) {
			return true
		}
	}
	return false
}

// hasWord reports whether word is in src and no part of a longer name.
func hasWord(src, word string) bool {
	part := func(b byte) bool {
		return b == '_' || b == '$' || b >= 0x80 || b >= '0' && b <= '9' || b|0x20 >= 'a' && b|0x20 <= 'z'
	}
	for at := 0; ; at++ {
		i := strings.Index(src[at:], word)
		if i < 0 {
			return false
		}
		at += i
		end := at + len(word)
		if (at == 0 || !part(src[at-1]) || !part(word[0])) && (end == len(src) || !part(src[end])) {
			return true
		}
	}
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
	// Whether the project defines name in a script file, as one of types.
	defines := func(types ...string) *nameAnswers {
		return nameCheck(func(name string) (bool, error) {
			els, err := e.st.FindExact(ctx, name)
			n := 0
			for _, el := range els {
				if el.Name != name {
					continue
				}
				n++
				if index.IsScriptPath(el.FilePath) && slices.Contains(types, el.ElementType) {
					return true, nil
				}
			}
			// The lookup is capped, so a name that fills it may hide one.
			return n >= findExactCap, err
		})
	}
	callable, isMethod := defines("function", "method", "class"), defines("method")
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
	addSites(found, seed.FilePath, sites)
	out = e.listSites(out, found)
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
