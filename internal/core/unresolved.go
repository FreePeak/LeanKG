package core

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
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
	Total      int
	Unverified bool
}

func (u unresolvedSites) note() string {
	return fmt.Sprintf("%d call site(s) with that name have an unresolved receiver (possible, not counted): check them.", u.Total)
}

type wantedName struct {
	method bool            // some target is a method: x.Name may reach it
	dirs   map[string]bool // directories of the targets that are functions
}

type useKey struct {
	file string
	line int
	name string
}

// possibleCallers is the sites that may call one of targets.
func (e *Engine) possibleCallers(ctx context.Context, targets []string) (unresolvedSites, error) {
	var out unresolvedSites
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
		}
	}
	if len(wanted) == 0 {
		out.Unverified = true
		return out, nil
	}
	// An edge to any element of the same name accounts for the site.
	attributed := map[useKey]bool{}
	for name := range wanted {
		els, err := e.st.FindExact(ctx, name)
		if err != nil {
			return out, err
		}
		var same []string
		for _, el := range els {
			if el.Name == name {
				same = append(same, el.QualifiedName)
			}
		}
		if err := eachSite(ctx, reads, same, true, func(s graph.Site) {
			attributed[useKey{s.File, s.Line, name}] = true
		}); err != nil {
			return out, err
		}
	}
	files, err := e.st.ElementFiles(ctx)
	if err != nil {
		return out, err
	}
	files = slices.DeleteFunc(files, func(f string) bool { return path.Ext(f) != ".go" })
	names := make([]string, 0, len(wanted))
	for name := range wanted {
		names = append(names, name)
	}
	return e.scanUses(ctx, files, names, func(file string, u index.GoUse) bool {
		w := wanted[u.Name]
		if w == nil || !u.Call || attributed[useKey{file, u.Line, u.Name}] {
			return false
		}
		switch {
		case u.Method:
			return w.method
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
}

// possibleCallees is the x.Name calls inside qn, named like an indexed method,
// that no edge from qn accounts for.
func (e *Engine) possibleCallees(ctx context.Context, qn string) (unresolvedSites, error) {
	var out unresolvedSites
	reads := e.graphReads()
	seed, ok, err := elementByQN(ctx, reads, qn)
	if err != nil {
		return out, err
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
	// Only the names called inside qn are looked up, each once.
	methods := map[string]bool{}
	var lookupErr error
	isMethod := func(name string) bool {
		found, seen := methods[name]
		if !seen && lookupErr == nil {
			found, lookupErr = e.st.HasMethod(ctx, name)
			methods[name] = found
		}
		return found
	}
	out, err = e.scanUses(ctx, []string{seed.FilePath}, nil, func(file string, u index.GoUse) bool {
		return u.Method && u.Call && u.Line >= seed.LineStart && u.Line <= seed.LineEnd &&
			!attributed[useKey{file, u.Line, u.Name}] && isMethod(u.Name)
	})
	return out, cmp.Or(err, lookupErr)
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
	found := map[string]bool{}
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
		mu.Lock()
		defer mu.Unlock()
		for _, u := range uses {
			if match(file, u) {
				found[fmt.Sprintf("%s:%d", file, u.Line)] = true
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
	return out, nil
}

func splitSite(site string) (file string, line int) {
	i := strings.LastIndexByte(site, ':')
	_, _ = fmt.Sscan(site[i+1:], &line)
	return site[:i], line
}
