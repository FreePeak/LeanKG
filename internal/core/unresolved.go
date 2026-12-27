package core

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/FreePeak/LeanKG/internal/graph"
	"github.com/FreePeak/LeanKG/internal/index"
)

// possibleShown caps the unresolved sites an answer lists; the total counts all.
const possibleShown = 10

// unresolvedSites are the Go use sites that may belong to a relation answer but
// that no edge attributes, because the receiver or package was not resolved.
// Unverified means the question could not be checked (not Go, not callable, or
// the sources are not readable), so the answer must not be called complete.
type unresolvedSites struct {
	Sites      []string // "<file>:<line>", production files first, capped
	Text       []string // the source line of each site
	Total      int
	InTests    int // sites of Total in test files
	Unverified bool
	Note       string // the calls that leave the repository, on one line
	Unsearched string // files that hold an asked name and are not indexed
}

func (u unresolvedSites) note() string {
	return fmt.Sprintf("%d call site(s)%s with that name have an unresolved receiver (possible, not counted): check them.", u.Total, InTests(u.InTests))
}

type wantedName struct {
	method  bool            // some target is a method: x.Name may reach it
	renamed bool            // a function's package is not named like its directory, so pkg.Name reads as x.Name
	dirs    map[string]bool // directories of the targets that are functions
}

// renamedPackage reports whether the package of file is imported under a name
// that its import path does not give.
func (e *Engine) renamedPackage(file string) bool {
	if e.projectDir == "" || !filepath.IsLocal(filepath.FromSlash(file)) {
		return false
	}
	f, err := parser.ParseFile(token.NewFileSet(), filepath.Join(e.projectDir, filepath.FromSlash(file)), nil, parser.PackageClauseOnly)
	if err != nil {
		return false
	}
	name := strings.TrimSuffix(f.Name.Name, "_test")
	return name != "main" && name != path.Base(path.Dir(file))
}

type useKey struct {
	file string
	line int
	name string
}

// possibleCallers is the sites that may call one of targets.
func (e *Engine) possibleCallers(ctx context.Context, targets []string, keep func(string) bool) (unresolvedSites, error) {
	var out unresolvedSites
	if scriptTargets(targets) {
		return e.scriptCallers(ctx, targets, keep)
	}
	reads := e.graphReads()
	wanted := map[string]*wantedName{}
	for _, qn := range targets {
		el, ok, err := elementByQN(ctx, reads, qn)
		if err != nil {
			return out, err
		}
		if !ok || el.ElementType != "function" && el.ElementType != "method" {
			continue
		}
		if path.Ext(el.FilePath) != ".go" {
			out.Unverified = true
			return out, nil
		}
		w := wanted[el.Name]
		if w == nil {
			w = &wantedName{dirs: map[string]bool{}}
			wanted[el.Name] = w
		}
		if el.ElementType == "method" {
			w.method = true
		} else {
			w.dirs[path.Dir(el.FilePath)] = true
			w.renamed = w.renamed || e.renamedPackage(el.FilePath)
		}
	}
	if len(wanted) == 0 {
		out.Unverified = true
		return out, nil
	}
	attributed, err := e.accounted(ctx, reads, targets, wanted)
	if err != nil {
		return out, err
	}
	// Every indexed file, not only those with elements: a file of blank
	// declarations has none.
	records, err := e.st.Files(ctx)
	if err != nil {
		return out, err
	}
	var files []string
	for _, f := range records {
		if path.Ext(f.Path) == ".go" && keep(f.Path) {
			files = append(files, f.Path)
		}
	}
	slices.Sort(files)
	names := make([]string, 0, len(wanted))
	for name := range wanted {
		names = append(names, name)
	}
	out, err = e.scanUses(ctx, files, names, func(file string, u index.GoUse) bool {
		w := wanted[u.Name]
		if w == nil || attributed[useKey{file, u.Line, u.Name}] {
			return false
		}
		switch {
		case u.Method:
			return w.method || w.renamed
		case u.Import != "":
			for dir := range w.dirs {
				if strings.HasSuffix(u.Import, "/"+dir) {
					return true
				}
			}
			return false
		}
		return w.dirs[path.Dir(file)]
	})
	if err != nil || out.Total > 0 {
		return out, err
	}
	// Nothing open in the indexed files: "complete" also needs the others.
	out.Unsearched, err = e.unsearched(names, func(f string) bool { return strings.HasSuffix(f, ".go") && keep(f) })
	out.Unverified = out.Unverified || out.Unsearched != ""
	return out, err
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
	var embedders func(string) []string
	if slices.ContainsFunc(slices.Collect(maps.Values(wanted)), func(w *wantedName) bool { return w.method }) {
		types, err := e.st.GoTypes(ctx)
		if err != nil {
			return nil, err
		}
		embedders = typeEmbedders(types)
	}
	out, concrete, spec := map[useKey]bool{}, map[useKey]bool{}, map[useKey]bool{}
	embedded := map[string]bool{}
	for name := range wanted {
		els, err := e.st.FindExact(ctx, name)
		if err != nil {
			return nil, err
		}
		for _, el := range els {
			if el.Name != name {
				continue
			}
			isSpec := graph.IsInterfaceSpec(el)
			if dir, owner, ok := receiverOf(el.QualifiedName); ok && isTarget[el.QualifiedName] && !isSpec && embedders != nil && len(embedders(dir+" "+owner)) > 0 {
				embedded[name] = true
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
		return out, nil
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
	out, err = e.scanUses(ctx, []string{seed.FilePath}, nil, calls.classify)
	out.Note = calls.note()
	return out, cmp.Or(err, calls.lookupErr)
}

// eachSite visits the call and reference sites of qns.
func eachSite(ctx context.Context, reads qnReads, qns []string, incoming bool, visit func(graph.Site)) error {
	for _, rel := range []string{"calls", "references"} {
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

// scanUses parses the files that spell one of names (all files when names is
// nil) and collects the uses match accepts. Files are read and parsed side by
// side, most of the time being file opens; match runs one call at a time.
func (e *Engine) scanUses(ctx context.Context, files, names []string, match func(string, index.GoUse) bool) (unresolvedSites, error) {
	var out unresolvedSites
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
		src, err := os.ReadFile(filepath.Join(e.projectDir, filepath.FromSlash(file)))
		if err != nil {
			if !errors.Is(err, fs.ErrNotExist) {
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
	var next atomic.Int64
	var wg sync.WaitGroup
	for range min(len(files), runtime.GOMAXPROCS(0)) {
		wg.Go(func() {
			for i := int(next.Add(1)) - 1; i < len(files) && ctx.Err() == nil; i = int(next.Add(1)) - 1 {
				scan(files[i])
			}
		})
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return out, err
	}
	out.Unverified = out.Unverified || read == 0
	return listSites(out, found), nil
}

// listSites orders found (site -> source line), production files first, and
// caps what is listed.
func listSites(out unresolvedSites, found map[string]string) unresolvedSites {
	for site := range found {
		out.Sites = append(out.Sites, site)
	}
	slices.SortFunc(out.Sites, func(a, b string) int {
		fa, la := splitSite(a)
		fb, lb := splitSite(b)
		return cmp.Or(boolCompare(isTestPath(fa), isTestPath(fb)), cmp.Compare(fa, fb), cmp.Compare(la, lb))
	})
	out.Total = len(out.Sites)
	for _, site := range out.Sites {
		if file, _ := splitSite(site); isTestPath(file) {
			out.InTests++
		}
	}
	out.Sites = out.Sites[:min(out.Total, possibleShown)]
	for _, site := range out.Sites {
		out.Text = append(out.Text, found[site])
	}
	return out
}

func splitSite(site string) (file string, line int) {
	i := strings.LastIndexByte(site, ':')
	_, _ = fmt.Sscan(site[i+1:], &line)
	return site[:i], line
}

// lines is the listed sites, each with its source line.
func (u unresolvedSites) lines() []string {
	out := make([]string, len(u.Sites))
	for i, site := range u.Sites {
		out[i] = site + " | " + u.Text[i]
	}
	return out
}

// InTests says how many of a printed count are in test files, so that a mixed
// number does not read as production use.
func InTests(n int) string {
	if n == 0 {
		return ""
	}
	return fmt.Sprintf(" (%d in tests)", n)
}
