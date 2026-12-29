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
	"sync"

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
	scan := index.NewTSScan(e.projectDir, files)
	return scan, files, scan.Services(ctx, e.st)
}

// scriptTargets reports whether targets are script elements.
func scriptTargets(targets []string) bool {
	return len(targets) > 0 && !slices.ContainsFunc(targets, func(qn string) bool { return !index.IsScriptPath(fileOfQN(qn)) })
}

// scriptAsk is what one set of targets looks for in the script files, and what
// the files hold of it.
type scriptAsk struct {
	lost notRead // the files that could not be read
	// types says that a target can be named in a type, values that one is more
	// than a type: it can be called.
	types, values bool
	// global: a target that can be named in a type is seen without an import,
	// so a type name that a file does not declare or import can be it.
	global bool
	// data says that every target is a constant: a value that is stored is
	// followed by its calls, as each read of the property that holds it is no
	// use of its name. own is the names the targets have themselves.
	data bool
	// literal: a target is a constant of index.LiteralKey.
	literal bool
	own     map[string]bool
	targets []string
	decls   []declared
	// rest is the lines, by file, of the files not read that can name a target:
	// they are listed as possible sites.
	rest  map[string][]int
	asked []string // the targets the question names; all of them when nil
	deep  bool     // the answer goes on from what uses a target

	wanted, names map[string]bool
	methods       map[string]bool // names a property read may reach
	// A call of a method's name on a class that its class extends or implements
	// may run it: bases holds those classes by name, anyBase the names for which
	// one could not be named.
	bases   map[string]map[string]bool
	anyBase map[string]bool
	// A use bound by an import may spell no name: "import f from './a'".
	attributed map[useKey]bool
	bound      map[string]bool

	search    map[string]bool // names the current round looks for
	read      map[string]bool
	holds     []string                 // the files read
	uses      map[string][]index.TSUse // those that matter; none for a file not read to its end
	templates map[string][]index.TSUse
	exported  []string // names an export gives a target, found in the current round
	stored    map[string]bool
	later     *lateSites
	// Which files the question reads: pick is those of the current round and
	// looked those of all rounds. capped says that a round left some out.
	near         func() (nearness, error) // asked of the store once, when a round cuts
	pick, looked map[string]bool
	capped       bool
}

// declared is one target of a question.
type declared struct {
	qn, file, name   string
	method, onlyType bool
}

func newScriptAsk(targets []string) *scriptAsk {
	return &scriptAsk{targets: targets, wanted: map[string]bool{}, names: map[string]bool{}, methods: map[string]bool{},
		bases: map[string]map[string]bool{}, anyBase: map[string]bool{}, attributed: map[useKey]bool{}, bound: map[string]bool{},
		read: map[string]bool{}, uses: map[string][]index.TSUse{}, templates: map[string][]index.TSUse{},
		stored: map[string]bool{}, later: newLateSites(), looked: map[string]bool{}}
}

// keepUses holds of file what matters under the names known now, copied to its
// own size: the list it comes from holds every use of the file.
func (a *scriptAsk) keepUses(file string, all []index.TSUse) {
	a.later.note(file, all, a.names)
	found := slices.Concat(all, a.templates[file])
	found = slices.DeleteFunc(found, func(u index.TSUse) bool { return !matters(u, a.names, a.wanted) })
	a.uses[file] = append(make([]index.TSUse, 0, len(found)), found...)
}

// scriptCallers is, for each of sets, the sites that may use one of its
// targets. The files are read and parsed once for all sets. keep is the query's
// scope.
func (e *Engine) scriptCallers(ctx context.Context, keep func(string) bool, sets ...*sought) ([]unresolvedSites, error) {
	out := make([]unresolvedSites, len(sets))
	reads := e.graphReads()
	scan, files, err := e.scriptScan(ctx)
	if err != nil || scan == nil {
		for i := range out {
			out[i].Unverified = true
		}
		return out, err
	}
	var asks []*scriptAsk
	at := []int{} // the set of each ask
	for i, set := range sets {
		a, err := e.scriptAsk(ctx, reads, set.targets)
		if err != nil {
			return out, err
		}
		if a != nil {
			a.asked, a.deep = set.asked, set.deep
			if len(a.asked) == 0 {
				a.asked = set.targets
			}
			a.near = sync.OnceValues(func() (nearness, error) { return e.nearness(ctx, reads, a.asked) })
			asks, at = append(asks, a), append(at, i)
		}
	}
	if len(asks) == 0 {
		return out, nil
	}
	// A file that an import leads to and that will be read is parsed once.
	scan.Want(func(rel string, src []byte) bool {
		return slices.ContainsFunc(asks, func(a *scriptAsk) bool {
			return a.pick[rel] && (a.bound[rel] || spells(string(src), a.search))
		})
	})
	holders, err := e.scriptUses(ctx, scan, files, keep, asks)
	if err != nil {
		return out, err
	}
	scan.Want(nil)
	// Read after the files: a target's own file is then not parsed for this alone.
	for _, a := range asks {
		if err := a.ancestors(ctx, reads, scan); err != nil {
			return out, err
		}
	}
	narrow := e.narrower(ctx, scan, files)
	for n, a := range asks {
		var unread *unreadFiles
		if a.capped {
			if unread, err = a.unread(narrow, files, holders, e.readLimit()); err != nil {
				return out, err
			}
		}
		if out[at[n]], err = e.scriptSites(ctx, scan, keep, a); err != nil {
			return out, err
		}
		out[at[n]].Unread = unread
	}
	if e.onScan != nil {
		e.onScan(scan.Parses())
	}
	return out, nil
}

// scriptAsk is the question for targets, nil when nothing can use one of them.
func (e *Engine) scriptAsk(ctx context.Context, reads qnReads, targets []string) (*scriptAsk, error) {
	a := newScriptAsk(targets)
	a.data = true
	for _, qn := range targets {
		el, ok, err := elementByQN(ctx, reads, qn)
		if err != nil {
			return nil, err
		}
		if !ok || el.ElementType == "module" {
			continue // nothing uses a file's top level
		}
		a.wanted[qn], a.names[el.Name] = true, true
		a.decls = append(a.decls, declared{qn, el.FilePath, el.Name, el.ElementType == "method", el.ElementType == "type"})
		a.methods[el.Name] = a.methods[el.Name] || el.ElementType == "method"
		a.types = a.types || el.ElementType == "type" || el.ElementType == "class"
		a.values = a.values || el.ElementType != "type"
		a.data = a.data && el.ElementType == "constant"
		a.literal = a.literal || el.Metadata[index.LiteralKey] == true
	}
	if len(a.wanted) == 0 {
		return nil, nil
	}
	if err := eachSite(ctx, reads, targets, true, func(s graph.Site) {
		a.attributed[useKey{file: s.File, line: s.Line}], a.bound[s.File] = true, true
	}); err != nil {
		return nil, err
	}
	// A target exported under another name is used under that one.
	aliases, err := index.ScriptAliases(ctx, e.st, a.wanted)
	if err != nil {
		return nil, err
	}
	for _, alias := range aliases {
		a.names[alias] = true
	}
	a.search, a.own = a.names, maps.Clone(a.names)
	return a, nil
}

// may reports that a use of u's form can be one of a target: a name in a type
// is no function, and a type is not called.
func (a *scriptAsk) may(u index.TSUse) bool {
	if u.Type {
		return a.types && (!u.Ambient || a.global)
	}
	return !u.Call || a.values
}

// ancestors reads the classes whose method of a target's name may run it.
func (a *scriptAsk) ancestors(ctx context.Context, reads qnReads, scan *index.TSScan) error {
	for _, qn := range a.targets {
		el, ok, err := elementByQN(ctx, reads, qn)
		if err != nil {
			return err
		}
		if ok && el.ElementType != "method" && el.ElementType != "module" {
			if dual, member := scan.Dual(el.FilePath, qn); dual {
				a.both(qn, el.Name, member)
				a.global = a.global || scan.Global(el.FilePath)
			}
		}
		if ok && (el.ElementType == "type" || el.ElementType == "class") {
			a.global = a.global || scan.Global(el.FilePath)
		}
		if !ok || el.ElementType != "method" {
			continue
		}
		classes, unknown := scan.Ancestors(el.FilePath, qn)
		if a.bases[el.Name] == nil {
			a.bases[el.Name] = map[string]bool{}
		}
		maps.Copy(a.bases[el.Name], classes)
		a.anyBase[el.Name] = a.anyBase[el.Name] || unknown
	}
	return nil
}

// both records that the target qn is named in types and as a value. A member of
// a namespace is also read as a property, "ns.name".
func (a *scriptAsk) both(qn, name string, member bool) {
	a.types, a.values = true, true
	a.methods[name] = a.methods[name] || member
	for i := range a.decls {
		if a.decls[i].qn == qn {
			a.decls[i].onlyType = false
		}
	}
}

// unread is the files that can name a target of a and that no round looked at.
// Up to limit of them are listed by their lines (a.rest); of more, the count and
// the nearest are told. nil when there is none to tell.
func (a *scriptAsk) unread(n *narrower, files []string, holders []func([]string) bool, limit int) (*unreadFiles, error) {
	names := slices.Sorted(maps.Keys(a.names))
	var left []string
	for i, file := range files {
		if holders[i] != nil && !a.read[file] && !a.looked[file] && (a.bound[file] || holders[i](names)) {
			left = append(left, file)
		}
	}
	left, lines := a.couldName(n, left)
	if len(left) == 0 {
		return nil, nil
	}
	if len(left) <= limit && len(lines) == len(left) {
		a.rest = lines
		return nil, nil
	}
	near, err := a.near()
	if err != nil {
		return nil, err
	}
	near.sort(left, a.bound)
	asked := map[string]bool{}
	for _, qn := range a.asked {
		asked[bareName(qn)] = true
	}
	shown := slices.Sorted(maps.Keys(asked))
	if len(shown) > 1 || len(names) > 1 {
		shown = names
	}
	return &unreadFiles{names: shown, count: len(left), best: left[:min(len(left), bestUnread)]}, nil
}

// choose sets the files a round reads for a: all that may hold a name it looks
// for, or, past limit, the nearest of them. limit 0 is none.
func (a *scriptAsk) choose(files []string, holders []func([]string) bool, round, limit int) error {
	a.pick = map[string]bool{}
	names := slices.Collect(maps.Keys(a.search))
	var may []string
	for i, file := range files {
		if holders[i] != nil && !a.read[file] && (round == 0 && a.bound[file] || holders[i](names)) {
			may = append(may, file)
		}
	}
	if limit > 0 && len(may) > limit {
		near, err := a.near()
		if err != nil {
			return err
		}
		near.sort(may, a.bound)
		may, a.capped = may[:limit], true
	}
	for _, file := range may {
		a.pick[file], a.looked[file] = true, true
	}
	return nil
}

// scriptSites is the sites of what was read for a.
func (e *Engine) scriptSites(ctx context.Context, scan *index.TSScan, keep func(string) bool, a *scriptAsk) (unresolvedSites, error) {
	var out unresolvedSites
	slices.Sort(a.holds)
	found := map[string]string{}
	unread := map[string]bool{} // files that hold a name and were not parsed
	// What is left out of a file can be what a type or a constant asked about is
	// used through, and what an impact walk goes on from.
	cut := map[string]bool{}
	through := a.types || a.data || a.deep || len(a.asked) < len(a.targets)
	given := map[handedTo]bool{}
	positional := "" // the first site that returns a target in an array
	for _, file := range a.holds {
		ok := a.uses[file] != nil
		if !ok || scan.Partial(file) {
			unread[file], out.Unverified = true, true
		}
		if through && scan.LeftOut(file) {
			cut[file], out.Unverified = true, true
		}
		var sites []int
		for _, u := range a.uses[file] {
			// An unknown "x.name" that is only read can hand on a method, or a
			// function that was stored under that name somewhere. A plain function
			// nobody stored is not on x.
			open := u.Open && a.names[u.Name] && a.may(u) && (!u.Member || u.Call || u.Type || a.methods[u.Name] || a.stored[u.Name] && !u.Write && (!a.data || a.own[u.Name]) || u.Under != "")
			virtual := u.Member && u.On != "" && (a.bases[u.Name][u.On] || a.anyBase[u.Name])
			hit := a.wanted[u.Target] && u.Source != u.Target || open || virtual
			if hit && !a.attributed[useKey{file: file, line: u.Line}] {
				sites = append(sites, u.Line)
			}
			if a.wanted[u.Target] && u.Into != "" {
				given[handedTo{u.Into, u.Prop}] = true
			}
			if a.wanted[u.Target] && u.Positional && positional == "" {
				positional = fmt.Sprintf("%s:%d", file, u.Line)
			}
		}
		addSites(found, file, sites)
	}
	for file, lines := range a.rest {
		lines = slices.DeleteFunc(slices.Clone(lines), func(n int) bool { return a.attributed[useKey{file: file, line: n}] })
		addSites(found, file, lines)
	}
	if err := e.handedCalls(ctx, scan, given, keep, a.attributed, found); err != nil {
		return out, err
	}
	out = e.listSites(out, found)
	out.Unsearched = unreadNote(unread)
	if len(cut) > 0 {
		list := slices.Sorted(maps.Keys(cut))
		out.Unsearched = strings.TrimPrefix(out.Unsearched+"\nnot every type and constant is indexed in "+OneLine(strings.Join(list[:min(len(list), externalShown)], ", ")), "\n")
	}
	if a.data {
		for name := range a.stored {
			if !a.own[name] {
				out.Unverified = true
				out.Unsearched = strings.TrimPrefix(out.Unsearched+"\nalso held under another name: reads of it there are not listed", "\n")
				break
			}
		}
	}
	if a.literal {
		out.Unverified = true
		out.Unsearched = strings.TrimPrefix(out.Unsearched+"\na literal constant: reads by a computed key, by destructuring or of its whole module are not all listed", "\n")
	}
	if positional != "" {
		out.Unverified = true
		out.Unsearched = strings.TrimPrefix(out.Unsearched+"\nreturned in an array at "+positional+": calls under the reader's names are not listed", "\n")
	}
	if out.Total > 0 {
		return out, nil
	}
	// As for Go: "complete" also needs the files the index leaves out.
	list := slices.Sorted(maps.Keys(a.names))
	left, err := e.unsearched(ctx, list, func(f string) bool { return index.IsScriptSource(f) && keep(f) })
	left = strings.Replace(left, "too large to index", "not indexed", 1)
	out.Unsearched = strings.TrimPrefix(out.Unsearched+"\n"+left, "\n")
	out.Unsearched = strings.TrimSuffix(out.Unsearched, "\n")
	out.Unverified = out.Unverified || out.Unsearched != ""
	out.notChecked(a.lost.note())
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
		if !u.Open || u.Type || names[u.Name] || u.Member && !u.Call && u.Write && u.Under == "" {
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

// spareFiles bounds the files whose uses are held for another ask: past it, a
// further name found later parses a file again.
const spareFiles = 512

// parsedUses is what a file parsed for one ask holds for the others: the uses
// that may matter under any name, and what it exports.
type parsedUses struct {
	uses     []index.TSUse
	exported map[string]string
}

// mayMatter reports that u matters for some names and targets.
func mayMatter(u index.TSUse) bool { return u.Open || u.On != "" || u.Target != "" || u.Into != "" }

// scriptUses reads the uses of the files that spell one of an ask's names or
// hold an edge to one of its targets, the nearest of them when they are many,
// and keeps those that matter: all of them together are most of a large
// project's memory. A wanted function that one of them stores under a property
// name is searched under that name too, which is added to names and stored. A
// file is parsed once for all asks. holders tells, for each file in scope,
// whether it may hold a name.
func (e *Engine) scriptUses(ctx context.Context, scan *index.TSScan, files []string, keep func(string) bool,
	asks []*scriptAsk,
) (holders []func([]string) bool, err error) {
	sets := e.words()
	defer sets.Save()
	holders = make([]func([]string) bool, len(files))
	sideBySide(ctx, len(files), func(i int) {
		if keep(files[i]) {
			holders[i] = sets.Holder(files[i])
		}
	})
	limit := e.readLimit()
	if ctx.Value(fullScanKey{}) != nil {
		limit = 0
	}
	// With more asks than one, a file may be wanted by another in a later round.
	spare := map[string]parsedUses{}
	for round := 0; round < storeRounds; round++ {
		var live []*scriptAsk
		for _, a := range asks {
			if len(a.search) > 0 {
				live = append(live, a)
				if err := a.choose(files, holders, round, limit); err != nil {
					return nil, err
				}
			}
		}
		if len(live) == 0 {
			break
		}
		var picked []string
		for _, file := range files {
			if slices.ContainsFunc(live, func(a *scriptAsk) bool { return a.pick[file] }) {
				picked = append(picked, file)
			}
		}
		// Reading and parsing are most of the time, so those run side by side.
		parsedBefore := make(map[string]bool, len(spare))
		for file := range spare {
			parsedBefore[file] = true
		}
		type taker struct {
			a          *scriptAsk
			inTemplate []index.TSUse
		}
		type loaded struct {
			parsed *index.ParsedScript // nil when an earlier round parsed it
			takers []taker
		}
		added := map[*scriptAsk][]string{}
		// Files are parsed side by side and taken one at a time, each to be
		// dropped before the next: only parseAhead of them wait, parsed. No ask's
		// read is written until every load has run.
		inOrder(ctx, len(picked), parseAhead, func(i int) (l loaded) {
			file := picked[i]
			data, _, err := sets.Read(file, nil)
			for _, a := range live {
				if a.pick[file] {
					a.lost.add(file, err)
				}
			}
			// A file that cannot be read is kept: the scan reports it.
			if data == nil {
				data = []byte{}
			}
			src := string(data)
			for _, a := range live {
				if a.pick[file] && (err != nil || round == 0 && a.bound[file] || spells(src, a.search)) {
					l.takers = append(l.takers, taker{a, templateUses(src, a.search)})
				}
			}
			if len(l.takers) > 0 && !parsedBefore[file] {
				p := scan.Parse(file, data)
				l.parsed = &p
			}
			return l
		}, func(i int, l loaded) {
			if len(l.takers) == 0 {
				return
			}
			file := picked[i]
			var uses []index.TSUse
			var exported map[string]string
			ok := true
			if l.parsed != nil {
				scan.Add(*l.parsed)
				if uses, ok = scan.Uses(file); ok {
					exported = scan.Exported(file)
					// Only an ask that has not read the file may ask for it later.
					if len(spare) < spareFiles && slices.ContainsFunc(asks, func(a *scriptAsk) bool {
						return !a.read[file] && !slices.ContainsFunc(l.takers, func(t taker) bool { return t.a == a })
					}) {
						kept := slices.DeleteFunc(slices.Clone(uses), func(u index.TSUse) bool { return !mayMatter(u) })
						spare[file] = parsedUses{slices.Clip(kept), exported}
					}
				}
				scan.Forget(file)
			} else {
				held := spare[file]
				uses, exported = held.uses, held.exported
			}
			for _, t := range l.takers {
				added[t.a] = append(added[t.a], file)
				if t.inTemplate != nil {
					t.a.templates[file] = t.inTemplate
				}
				if ok {
					t.a.keepUses(file, uses)
				}
				for name, target := range exported {
					if t.a.wanted[target] {
						t.a.exported = append(t.a.exported, name)
					}
				}
			}
		})
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		for _, a := range live {
			a.next(added[a])
		}
	}
	return holders, nil
}

// readLimit is how many files of a name one round reads.
func (e *Engine) readLimit() int { return cmp.Or(e.nearFiles, nearFiles) }

func (e *Engine) narrower(ctx context.Context, scan *index.TSScan, files []string) *narrower {
	sets := e.words()
	return &narrower{ctx: ctx, scan: scan, files: files, code: map[string]loadedCode{}, reachs: map[string]map[string]bool{},
		read: func(file string) string {
			src, _, _ := sets.Read(file, nil)
			return string(src)
		}}
}

// next records the files read in a round and sets the names the next one looks
// for.
func (a *scriptAsk) next(added []string) {
	for _, file := range added {
		a.read[file] = true
	}
	a.holds = append(a.holds, added...)
	next := map[string]bool{}
	add := func(name string) {
		if name == "default" { // an import binds a default export
			return
		}
		a.stored[name] = true
		if !a.names[name] {
			a.names[name], next[name] = true, true
		}
	}
	for _, file := range a.holds {
		for _, u := range a.uses[file] {
			// Only a value that resolves to a target gives it a new name: from
			// a mere "x.name" the names of half a project would follow.
			if u.Under != "" && a.wanted[u.Target] {
				add(u.Under)
			}
		}
	}
	for _, name := range a.exported {
		add(name)
	}
	a.exported = nil
	// A file looked at before a name was found may hold it.
	if len(next) > 0 {
		maps.DeleteFunc(a.looked, func(file string, _ bool) bool { return !a.read[file] })
	}
	// What was read before a name was found did not keep its uses under it.
	if len(next) > 0 {
		for _, file := range a.holds {
			a.uses[file] = append(a.uses[file], a.later.sites(file, next)...)
		}
	}
	a.search = next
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
	reads := e.graphReads()
	var named []graph.Site
	if err := eachSite(ctx, reads, []string{seed.QualifiedName}, false, func(s graph.Site) {
		named, edged[s.QN] = append(named, s), true
	}); err != nil {
		return out, err
	}
	for _, s := range named {
		// A type or a constant that is only named runs nothing, so it explains
		// no call of its line.
		if s.RelType != "calls" {
			el, ok, err := elementByQN(ctx, reads, s.QN)
			if err != nil {
				return out, err
			}
			if ok && (el.ElementType == "type" || el.ElementType == "constant") {
				continue
			}
		}
		attributed[s.Line] = true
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
	callable, isMethod := defines("function", "method", "class", "constant"), defines("method")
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
		if u.Static {
			continue // a name in a type runs nothing
		}
		missing := u.Target != "" && u.Target != seed.QualifiedName && !edged[u.Target] &&
			(u.Source == seed.QualifiedName || u.Call)
		open := u.Open && !attributed[u.Line] && (u.Call || u.Member && isMethod.of(u.Name)) && callable.of(u.Name)
		// Built: a constant holds it, so no name lookup and no edge can.
		if missing || open || u.Built {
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
