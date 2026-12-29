package core

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"go/parser"
	"go/token"
	"maps"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/FreePeak/LeanKG/internal/graph"
	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/store"
)

// The possible sites take the lines of the limit that the rows leave, and at
// least possibleFloor. A list that does not fit names only the sites near a
// target, at most possibleNear: the others share no more than the name.
const (
	possibleFloor = 10
	possibleNear  = 30
)

// unresolvedSites are the Go use sites that may belong to a relation answer but
// that no edge attributes, because the receiver or package was not resolved.
// Unverified means the question could not be checked (not Go, not callable, or
// the sources are not readable), so the answer must not be called complete.
type unresolvedSites struct {
	Sites      []string          // "<file>:<line>", all, in the order they are listed
	found      map[string]string // the source line of a site, "" until it is read
	far        map[string]bool   // the sites of Sites that are near no target
	Total      int
	AtLeast    bool // not every target was checked: Total is a lower bound
	InTests    int  // sites of Total in test files
	Unverified bool
	Note       string // the calls that leave the repository, on one line
	Unsearched string // files that hold an asked name and are not indexed
	Unread     *unreadFiles
}

func (u unresolvedSites) note() string {
	return fmt.Sprintf("%d call site(s)%s with that name have an unresolved receiver (possible, not counted): check them.", u.Total, InTests(u.InTests))
}

type wantedName struct {
	method  bool            // some target is a method: x.Name may reach it
	renamed bool            // a function's package is not named like its directory, so pkg.Name reads as x.Name
	dirs    map[string]bool // directories of the targets that are functions
	files   []string        // the files of the targets
	paths   []string        // the import paths go.mod gives dirs
}

// renamedPackage reports whether the package of file is imported under a name
// that its import path does not give.
func (e *Engine) renamedPackage(file string) bool {
	name := strings.TrimSuffix(e.packageName(file), "_test")
	return name != "" && name != "main" && name != path.Base(path.Dir(file))
}

// packageName is the name in the package clause of file, "" when it has none.
func (e *Engine) packageName(file string) string {
	if e.projectDir == "" || !filepath.IsLocal(filepath.FromSlash(file)) {
		return ""
	}
	name, _ := e.packageClause(file)
	return name
}

// packageClause is packageName with the error of reading file.
func (e *Engine) packageClause(file string) (string, error) {
	src, err := e.readFile(file)
	if err != nil {
		return "", err
	}
	f, err := parser.ParseFile(token.NewFileSet(), file, src, parser.PackageClauseOnly)
	if err != nil {
		return "", nil
	}
	return f.Name.Name, nil
}

type useKey struct {
	file string
	line int
	name string
}

// possibleCallers is the sites that may call one of the targets, production files
// first and, within them, the near ones: in the directory of an asked symbol,
// then in what imports it. Only Go imports are indexed, so elsewhere near is the
// directory.
func (e *Engine) possibleCallers(ctx context.Context, ask *sought, keep func(string) bool) (unresolvedSites, error) {
	out, err := e.findCallers(ctx, ask, keep)
	if err == nil {
		err = e.orderSites(ctx, &out, ask)
	}
	return out, err
}

// orderSites puts the sites found for ask in their order and adds to them what
// ask knows of them.
func (e *Engine) orderSites(ctx context.Context, out *unresolvedSites, ask *sought) (err error) {
	asked := ask.asked
	if len(asked) == 0 {
		asked = ask.targets
	}
	out.far, err = e.nearestFirst(ctx, asked, out.Sites)
	if err == nil && ask.then != nil {
		ask.then(out)
	}
	return err
}

// nearestFirst moves the sites near a target ahead of the rest, keeping each
// file's sites together, and returns the rest: a call of a shared name is
// likeliest near.
func (e *Engine) nearestFirst(ctx context.Context, targets []string, sites []string) (map[string]bool, error) {
	if len(sites) == 0 {
		return nil, nil
	}
	own, importers := map[string]bool{}, map[string]bool{}
	seen := map[string]bool{}
	for _, qn := range targets {
		file := fileOfQN(qn)
		own[path.Dir(file)] = true
		for _, end := range []string{path.Dir(file), file} {
			if seen[end] {
				continue
			}
			seen[end] = true
			rels, err := e.st.Incoming(ctx, end)
			if err != nil {
				return nil, err
			}
			for _, r := range rels {
				if r.RelType == "imports" {
					importers[r.Source] = true
				}
			}
		}
	}
	tier := func(site string) int {
		file, _ := splitSite(site)
		switch dir := path.Dir(file); {
		case own[dir]:
			return 0
		case importers[dir] || importers[file]:
			return 1
		}
		return 2
	}
	far := map[string]bool{}
	for _, site := range sites {
		if tier(site) == 2 {
			far[site] = true
		}
	}
	slices.SortStableFunc(sites, func(a, b string) int {
		x, _ := splitSite(a)
		y, _ := splitSite(b)
		return cmp.Or(boolCompare(isTestPath(x), isTestPath(y)), cmp.Compare(tier(a), tier(b)))
	})
	return far, nil
}

// findCallers is possibleCallers in no order but that of the files. With no site
// open, "complete" also needs the vendored code, which is not indexed.
func (e *Engine) findCallers(ctx context.Context, ask *sought, keep func(string) bool) (unresolvedSites, error) {
	out, err := e.findIndexed(ctx, ask, keep)
	if err != nil || out.Total > 0 || out.Unverified || scriptTargets(ask.targets) {
		return out, err
	}
	line, err := e.vendoredUsers(ctx, ask.targets, keep)
	out.Unsearched = joinLines([]string{out.Unsearched, line})
	out.Unverified = line != ""
	return out, err
}

// findIndexed is findCallers over the indexed files.
func (e *Engine) findIndexed(ctx context.Context, ask *sought, keep func(string) bool) (out unresolvedSites, err error) {
	var lost notRead
	defer func() { out.notChecked(lost.note()) }()
	targets := ask.targets
	if scriptTargets(targets) {
		found, err := e.scriptCallers(ctx, keep, ask)
		return found[0], err
	}
	reads := e.graphReads()
	wanted := map[string]*wantedName{}
	var foreign []string      // names of targets no open-use check covers
	var named []store.Element // targets whose calls are found by name
	var types []namedGoType   // Go type targets, whose uses are found by syntax
	var typed, rest []string  // the targets found by syntax, and the others
	unchecked := false        // a target whose uses nothing here looks for
	for _, qn := range targets {
		el, ok, err := elementByQN(ctx, reads, qn)
		if err != nil {
			return out, err
		}
		t, isType := namedGoType{}, false
		if ok {
			t, isType = e.namedGoTypeOf(el)
		}
		// A variable or a constant is looked for only in a walk that reaches it.
		if isType && (!t.value || len(targets) > 1) {
			types, typed = append(types, t), append(typed, qn)
			continue
		}
		rest = append(rest, qn)
		if ok && index.NameFamily(el.FilePath) != "" && runs(el.ElementType) {
			named = append(named, el)
			continue
		}
		if !ok || el.ElementType != "function" && el.ElementType != "method" {
			// A declaration of the root package, or one asked by itself.
			if ok && el.ElementType != "file" && path.Ext(el.FilePath) == ".go" {
				unchecked = true
				// A type whose file was not read comes here.
				_, err := e.packageClause(el.FilePath)
				lost.add(el.FilePath, err)
			}
			continue
		}
		if path.Ext(el.FilePath) != ".go" {
			// The name as a call spells it: a selector's first part.
			name, _, _ := strings.Cut(el.Name, ":")
			foreign = append(foreign, name)
			continue
		}
		w := wanted[el.Name]
		if w == nil {
			w = &wantedName{dirs: map[string]bool{}}
			wanted[el.Name] = w
		}
		w.files = append(w.files, el.FilePath)
		if el.ElementType == "method" {
			w.method = true
		} else {
			w.dirs[path.Dir(el.FilePath)] = true
			w.renamed = w.renamed || e.renamedPackage(el.FilePath)
		}
	}
	if len(types) > 0 {
		found, err := e.goTypeSites(ctx, typed, types, keep)
		if err != nil || len(rest) == 0 {
			return found, err
		}
		// A walk from a type reaches functions too: each kind is checked.
		others := *ask
		others.targets = rest
		out, err = e.findIndexed(ctx, &others, keep)
		return e.joinSites(out, found), err
	}
	if len(named) > 0 || len(foreign) > 0 || len(wanted) == 0 {
		var err error
		if len(named) > 0 {
			if out, err = e.nameCallers(ctx, targets, named, keep); err != nil {
				return out, err
			}
		}
		out.Unverified = true
		if len(foreign) > 0 {
			// Go has its own check, and a script source is no caller of these.
			other := func(f string) bool {
				return !strings.HasSuffix(f, ".go") && !index.IsScriptSource(f) && keep(f)
			}
			var listed string
			listed, err = e.notSearched(ctx, foreign, other)
			out.Unsearched = joinLines([]string{out.Unsearched, listed})
		}
		return out, err
	}
	attributed, err := e.accounted(ctx, reads, targets, wanted)
	if err != nil {
		return out, err
	}
	// The recursion of a target is no possible caller of it.
	own, err := e.selfCalls(ctx, reads, targets, &lost)
	if err != nil {
		return out, err
	}
	for qn, lines := range own {
		for _, line := range lines {
			attributed[useKey{fileOfQN(qn), line, qn[strings.LastIndexAny(qn, ".:")+1:]}] = true
		}
	}
	// Every indexed file, not only those with elements: a file of blank
	// declarations has none.
	records, err := e.st.Files(ctx)
	if err != nil {
		return out, err
	}
	known, err := e.importedAs(records, wanted, &lost)
	if err != nil {
		return out, err
	}
	unchecked = unchecked || !known
	records = slices.DeleteFunc(records, func(f store.FileRecord) bool { return path.Ext(f.Path) != ".go" || !keep(f.Path) })
	names := make([]string, 0, len(wanted))
	for name := range wanted {
		names = append(names, name)
	}
	if err := e.followEdits(ctx, e.graphReads(), attributed); err != nil {
		return out, err
	}
	// A function that shadows a predeclared name is called by an unqualified
	// use, which the index does not store.
	shadows := func(name string) bool { return len(wanted[name].dirs) > 0 && !store.StoresBareUses(name) }
	// The stored uses keep one method call of a name a line, so a file where a
	// row says one is read, to see whether the line makes another.
	rowsIn := map[string]bool{}
	for k := range attributed {
		if w := wanted[k.name]; w != nil && w.method {
			rowsIn[k.file] = true
		}
	}
	stored, files, err := e.storedUses(ctx, records, names, slices.ContainsFunc(names, shadows), rowsIn)
	if err != nil {
		return out, err
	}
	// The scan holds the store's connection, so the build rules are read first.
	programs := index.ProgramsOf(ctx, e.st)
	var targetFiles, sources []string
	for _, w := range wanted {
		targetFiles = append(targetFiles, w.files...)
	}
	for _, f := range records {
		sources = append(sources, f.Path)
	}
	programs.Seal(sources, targetFiles)
	rows := newGoRows(attributed)
	out, err = e.scanUses(ctx, files, names, stored, func(file string, u index.GoUse) bool {
		w := wanted[u.Name]
		if w == nil || rows.said(file, u) ||
			!slices.ContainsFunc(w.files, func(to string) bool { return programs.Links(file, to) }) {
			return false
		}
		switch {
		case u.Method:
			return w.method || w.renamed
		case u.Import != "":
			// go.mod's path, or one a vendored copy or a GOPATH layout ends.
			if slices.Contains(w.paths, u.Import) {
				return true
			}
			for dir := range w.dirs {
				if strings.HasSuffix(u.Import, "/"+dir) {
					return true
				}
			}
			return false
		}
		return w.dirs[path.Dir(file)]
	})
	out.Unverified = out.Unverified || unchecked
	if err == nil {
		var declared []string
		for _, w := range wanted {
			for _, file := range w.files {
				declared = append(declared, path.Dir(file))
			}
		}
		err = e.eitherModule(ctx, declared, &out)
	}
	if err != nil || out.Total > 0 {
		return out, err
	}
	// Nothing open in the indexed files: "complete" also needs the others.
	var left string
	left, err = e.unsearched(ctx, names, func(f string) bool { return strings.HasSuffix(f, ".go") && keep(f) })
	out.Unsearched = joinLines([]string{out.Unsearched, left})
	out.Unverified = out.Unverified || out.Unsearched != ""
	return out, err
}

// importedAs gives each function of wanted the import paths of its package, and
// marks it renamed where one of them does not name the package. known is false
// when go.mod does not say the path of one.
func (e *Engine) importedAs(records []store.FileRecord, wanted map[string]*wantedName, lost *notRead) (known bool, err error) {
	var lookup func(string) ([]string, bool)
	known = true
	for _, w := range wanted {
		for _, file := range w.files {
			dir := path.Dir(file)
			name, err := e.packageClause(file)
			lost.add(file, err)
			known = known && !refused(err)
			// Nothing imports a main package.
			if !w.dirs[dir] || name == "main" {
				continue
			}
			if lookup == nil {
				if lookup, err = index.LoadGoImportPaths(e.projectDir, goDirsOf(records)); err != nil {
					return false, err
				}
			}
			paths, ok := lookup(dir)
			w.paths, known = append(w.paths, paths...), known && ok
			w.renamed = w.renamed || name != "" && slices.ContainsFunc(paths, func(p string) bool {
				return name != index.DefaultPackageName(p)
			})
		}
	}
	return known, nil
}

// goDirsOf is the directories of the Go files of records.
func goDirsOf(records []store.FileRecord) map[string]bool {
	dirs := map[string]bool{}
	for _, r := range records {
		if strings.HasSuffix(r.Path, ".go") {
			dirs[path.Dir(r.Path)] = true
		}
	}
	return dirs
}

// joinSites is the sites of a and b, each listed once, with what either could
// not check.
func (e *Engine) joinSites(a, b unresolvedSites) unresolvedSites {
	found := maps.Clone(a.found)
	if found == nil {
		found = map[string]string{}
	}
	maps.Copy(found, b.found)
	out := unresolvedSites{Unverified: a.Unverified || b.Unverified, Note: a.Note, Unread: a.Unread,
		Unsearched: joinLines(slices.Compact([]string{a.Unsearched, b.Unsearched}))}
	return e.listSites(out, found)
}

// eitherModule leaves out not verified when a file of one of its sites imports
// the package of one of declared by a path that two modules declare: the site
// may mean the other one.
func (e *Engine) eitherModule(ctx context.Context, declared []string, out *unresolvedSites) error {
	if len(out.found) == 0 {
		return nil
	}
	records, err := e.st.Files(ctx)
	if err != nil {
		return err
	}
	dirs := goDirsOf(records)
	pathsOf, err := index.LoadGoImportPaths(e.projectDir, dirs)
	if err != nil {
		return err
	}
	dirsOf, err := index.ImportDirs(e.projectDir, dirs)
	if err != nil {
		return err
	}
	slices.Sort(declared)
	seen := map[string]bool{}
	for site := range out.found {
		file := site[:strings.LastIndexByte(site, ':')]
		if seen[file] || !strings.HasSuffix(file, ".go") {
			continue
		}
		seen[file] = true
		var src []byte
		for _, dir := range slices.Compact(declared) {
			paths, _ := pathsOf(dir)
			for _, p := range paths {
				if named := dirsOf(p, path.Dir(file)); len(named) < 2 || !slices.Contains(named, dir) {
					continue
				}
				if src == nil {
					// A site was found by reading the file; one gone since holds none.
					if src, err = e.readFile(file); err != nil {
						break
					}
				}
				if bytes.Contains(src, []byte(strconv.Quote(p))) {
					out.Unverified = true
					return nil
				}
			}
		}
	}
	return nil
}

// accounted is the sites an edge already explains. An edge to a target, or to
// another concrete element of the same name, explains its site. A call through
// an interface does not by itself: no implementer may have been linked. Nor can
// it rule out a target whose type is embedded, as the index links no promoted
// method to an interface.
func (e *Engine) accounted(ctx context.Context, reads qnReads, targets []string, wanted map[string]*wantedName) (map[useKey]bool, error) {
	isTarget := map[string]bool{}
	for _, qn := range targets {
		isTarget[qn] = true
	}
	var embedding embedders
	if slices.ContainsFunc(slices.Collect(maps.Values(wanted)), func(w *wantedName) bool { return w.method }) {
		var err error
		if embedding, err = e.embedders(ctx); err != nil {
			return nil, err
		}
	}
	out, concrete, spec := map[useKey]bool{}, map[useKey]bool{}, map[useKey]bool{}
	embedded := map[string]bool{}
	for name := range wanted {
		els, err := reads.FindNamed(ctx, name)
		if err != nil {
			return nil, err
		}
		for _, el := range els {
			if el.Name != name {
				continue
			}
			isSpec := graph.IsInterfaceSpec(el)
			if dir, owner, ok := receiverOf(el.QualifiedName); ok && isTarget[el.QualifiedName] && !isSpec && embedding != nil {
				by, err := embedding(dir + " " + owner)
				if err != nil {
					return nil, err
				}
				if len(by) > 0 {
					embedded[name] = true
				}
			}
			if err := eachSite(ctx, reads, []string{el.QualifiedName}, true, func(s graph.Site) {
				k := useKey{s.File, s.Line, name}
				switch {
				case isTarget[el.QualifiedName]:
					out[k] = true
				case isSpec:
					spec[k] = true
				default:
					concrete[k] = true
				}
			}); err != nil {
				return nil, err
			}
		}
	}
	for k := range concrete {
		if !spec[k] || !embedded[k.name] {
			out[k] = true
		}
	}
	return out, nil
}

// possibleCallees is the calls inside qn that may stay in the repository and
// that no edge from qn accounts for, with a note of those that leave it.
func (e *Engine) possibleCallees(ctx context.Context, qn string) (unresolvedSites, error) {
	var out unresolvedSites
	reads := e.graphReads()
	seed, ok, err := elementByQN(ctx, reads, qn)
	if err != nil {
		return out, err
	}
	if ok && index.IsScriptPath(seed.FilePath) {
		return e.scriptCallees(ctx, seed)
	}
	if !ok || path.Ext(seed.FilePath) != ".go" {
		out.Unverified = true
		if ok {
			out.Unsearched, err = e.listedUnreliable(ctx, func(f string) bool { return f == seed.FilePath })
		}
		return out, err
	}
	attributed := map[useKey]bool{}
	if err := eachSite(ctx, reads, []string{qn}, false, func(s graph.Site) {
		name := s.QN[strings.LastIndexAny(s.QN, ".:")+1:]
		attributed[useKey{seed.FilePath, s.Line, name}] = true
	}); err != nil {
		return out, err
	}
	calls, err := e.newOutbound(ctx, seed, attributed)
	if err != nil {
		return out, err
	}
	out, err = e.scanUses(ctx, []string{seed.FilePath}, nil, storedFiles{}, calls.classify)
	out.Note = calls.note()
	return out, cmp.Or(err, calls.lookupErr)
}

// eachSite visits the call and reference sites of qns.
func eachSite(ctx context.Context, reads qnReads, qns []string, incoming bool, visit func(graph.Site)) error {
	// No filter reads a caller's calls and references in one pass.
	rels := []string{""}
	if !incoming {
		rels = []string{"calls", "references"}
	}
	for _, rel := range rels {
		bySeed, err := graph.SitesBySeed(ctx, reads, qns, incoming, rel)
		if err != nil {
			return err
		}
		for _, sites := range bySeed {
			for _, s := range sites {
				visit(s)
			}
		}
	}
	return nil
}

// sideBySide runs do for 0 to n-1 on all processors and stops when ctx ends.
func sideBySide(ctx context.Context, n int, do func(int)) {
	var next atomic.Int64
	var wg sync.WaitGroup
	for range min(n, runtime.GOMAXPROCS(0)) {
		wg.Go(func() {
			for i := int(next.Add(1)) - 1; i < n && ctx.Err() == nil; i = int(next.Add(1)) - 1 {
				do(i)
			}
		})
	}
	wg.Wait()
}

// scanUses parses the files that spell one of names (all files when names is
// nil), takes the uses of the stored files from the index, and collects those
// match accepts. Files are read and parsed side by side, most of the time being
// file opens; match runs one call at a time.
func (e *Engine) scanUses(ctx context.Context, files, names []string, stored storedFiles, match func(string, index.GoUse) bool) (unresolvedSites, error) {
	var out unresolvedSites
	var lost notRead
	// A file indexed in part may miss an edge even when its text parses now.
	part, err := index.PartialSet(ctx, e.st)
	if err != nil {
		return out, err
	}
	found := map[string]string{}
	read := 0
	var mu sync.Mutex // guards out, found, read and match
	unverified := func() {
		mu.Lock()
		defer mu.Unlock()
		out.Unverified = true
	}
	scan := func(file string) {
		if e.projectDir == "" || !filepath.IsLocal(filepath.FromSlash(file)) {
			unverified()
			return
		}
		src, err := e.readFile(file)
		if err != nil {
			if refused(err) {
				lost.add(file, err)
				unverified()
			}
			return
		}
		mu.Lock()
		read++
		mu.Unlock()
		if names != nil && !slices.ContainsFunc(names, func(n string) bool { return bytes.Contains(src, []byte(n)) }) {
			return
		}
		if part[file] {
			unverified()
		}
		uses, err := index.GoUses(src)
		if err != nil {
			unverified()
			return
		}
		lines := strings.Split(string(src), "\n")
		mu.Lock()
		defer mu.Unlock()
		for _, u := range uses {
			if match(file, u) && u.Line >= 1 && u.Line <= len(lines) {
				found[fmt.Sprintf("%s:%d", file, u.Line)] = cutSource(lines[u.Line-1])
			}
		}
	}
	sideBySide(ctx, len(files), func(i int) { scan(files[i]) })
	err = ctx.Err()
	if err != nil {
		return out, err
	}
	if stored.each != nil {
		if err := stored.each(func(file string, u index.GoUse) {
			if match(file, u) {
				found[fmt.Sprintf("%s:%d", file, u.Line)] = "" // its text is read only if the site is listed
			}
		}); err != nil {
			return out, err
		}
	}
	out.Unverified = out.Unverified || read+stored.files == 0
	out.notChecked(lost.note())
	return e.listSites(out, found), nil
}

// listSites orders found (site -> source line, "" to read it if the site is
// listed), production files first, and counts them.
func (e *Engine) listSites(out unresolvedSites, found map[string]string) unresolvedSites {
	type placed struct {
		site, file string
		line       int
		test       bool
	}
	sorted := make([]placed, 0, len(found))
	for site := range found {
		file, line := splitSite(site)
		sorted = append(sorted, placed{site, file, line, isTestPath(file)})
	}
	slices.SortFunc(sorted, func(a, b placed) int {
		return cmp.Or(boolCompare(a.test, b.test), cmp.Compare(a.file, b.file), cmp.Compare(a.line, b.line))
	})
	for _, p := range sorted {
		out.Sites = append(out.Sites, p.site)
		if p.test {
			out.InTests++
		}
	}
	out.Total, out.found = len(out.Sites), found
	return out
}

// nearOnly is the rule for a list that does not fit: the near sites of sites,
// each "<file>:<line>" with or without its source, at most most of them.
func nearOnly(sites []string, far map[string]bool, most int) []string {
	out := []string{}
	for _, site := range sites {
		if at, _, _ := strings.Cut(site, " | "); !far[at] && len(out) < min(most, possibleNear) {
			out = append(out, site)
		}
	}
	return out
}

// farLeft is how many far sites listed does not name, and in how many files.
func farLeft(far map[string]bool, listed []string) (sites, files int) {
	named, in := map[string]bool{}, map[string]bool{}
	for _, site := range listed {
		at, _, _ := strings.Cut(site, " | ")
		named[at] = true
	}
	for site := range far {
		if !named[site] {
			sites++
			file, _ := splitSite(site)
			in[file] = true
		}
	}
	return sites, len(in)
}

// everyLimit is the limit that lists all lines of the rows of an answer and all
// its possible sites.
func everyLimit(lines, possible int) int { return lines + possible }

// sitesLeft says on one line what a list left out, and the call that lists all.
// far of the left ones are near no target, in files files. Only Go imports are
// indexed, so of other code it is not known that they share no more than the
// name.
func sitesLeft(left int, far map[string]bool, listed []string, call string) string {
	n, files := farLeft(far, listed)
	other := false
	for site := range far {
		file, _ := splitSite(site)
		other = other || !strings.HasSuffix(file, ".go")
	}
	switch {
	case n == 0:
		return fmt.Sprintf("(%d more possible sites not listed; %s lists all)", left, call)
	case other && n == left:
		return fmt.Sprintf("(%d more in other files; %s lists all)", left, call)
	case other:
		return fmt.Sprintf("(%d more possible sites not listed, %d of them in other files; %s lists all)", left, n, call)
	case n == left:
		return fmt.Sprintf("(%d far sites, in %d files, share only the name; %s lists all)", n, files, call)
	}
	return fmt.Sprintf("(%d more possible sites not listed, %d of them far, in %d files, sharing only the name; %s lists all)", left, n, files, call)
}

// listed is the sites an answer of limit lines names beside rows lines of rows,
// each with its source line. When they do not all fit, a compact answer names
// the near ones only (nearest) and a structured one the first that fit, near
// ones first. A site whose file cannot be read leaves u unverified.
func (e *Engine) listed(u *unresolvedSites, limit, rows int, nearest bool) []string {
	sites := u.Sites
	if room := max(limit-rows, possibleFloor); u.Total > room {
		if nearest {
			sites = nearOnly(sites, u.far, room)
		} else {
			sites = sites[:min(len(sites), room)]
		}
	}
	out := make([]string, 0, len(sites))
	var lost notRead
	text := e.sourceLines()
	for _, site := range sites {
		src := u.found[site]
		if src == "" {
			file, line := splitSite(site)
			var err error
			if src, err = text(file, line); err != nil {
				lost.add(file, err)
				u.Unverified = true
			}
		}
		out = append(out, site+" | "+src)
	}
	u.notChecked(lost.note())
	return out
}

func splitSite(site string) (file string, line int) {
	i := strings.LastIndexByte(site, ':')
	_, _ = fmt.Sscan(site[i+1:], &line)
	return site[:i], line
}

// InTests says how many of a printed count are in test files, so that a mixed
// number does not read as production use.
func InTests(n int) string {
	if n == 0 {
		return ""
	}
	return fmt.Sprintf(" (%d in tests)", n)
}
