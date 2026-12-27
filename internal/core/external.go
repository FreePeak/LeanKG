package core

import (
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/FreePeak/LeanKG/internal/graph"
	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/store"
)

// A callee answer may be called complete only when each call site is an edge or
// is named. The calls that leave the repository are named here: third-party
// ones by import path, the standard library's as a count, and calls through
// values by line.

// externalShown caps the third-party calls and the value call lines of a note.
const externalShown = 3

type outbound struct {
	seed       store.Element
	attributed map[useKey]bool
	inRepo     func(string) bool
	// has reports an indexed Go element of this name and type, in dir when
	// dir is set. Only the names the seed calls are looked up.
	has       func(name, elementType, dir string) bool
	lookupErr error

	external      []string
	stdlib, value map[string]bool
}

func (e *Engine) newOutbound(ctx context.Context, seed store.Element, attributed map[useKey]bool) (*outbound, error) {
	o := &outbound{seed: seed, attributed: attributed, stdlib: map[string]bool{}, value: map[string]bool{}}
	found := map[string][]store.Element{}
	o.has = func(name, elementType, dir string) bool {
		els, seen := found[name]
		if !seen && o.lookupErr == nil {
			els, o.lookupErr = e.st.FindExact(ctx, name)
			found[name] = els
		}
		return slices.ContainsFunc(els, func(el store.Element) bool {
			return el.Name == name && el.Language == "go" && el.ElementType == elementType &&
				(dir == "" || path.Dir(el.FilePath) == dir)
		})
	}
	records, err := e.st.Files(ctx)
	if err != nil {
		return nil, err
	}
	dirs := map[string]bool{}
	for _, f := range records {
		if path.Ext(f.Path) == ".go" {
			dirs[path.Dir(f.Path)] = true
		}
	}
	o.inRepo, err = index.RepoImports(e.projectDir, dirs)
	return o, err
}

// classify takes one use of the seed's file and reports whether it is a call
// that may stay inside the repository but has no edge; a call that leaves is
// recorded for the note.
func (o *outbound) classify(file string, u index.GoUse) bool {
	if !u.Call || u.Line < o.seed.LineStart || u.Line > o.seed.LineEnd || o.attributed[useKey{file, u.Line, u.Name}] {
		return false
	}
	site := path.Base(file) + ":" + strconv.Itoa(u.Line)
	leaves := func(imp, name string) {
		if first, _, _ := strings.Cut(imp, "/"); !strings.Contains(first, ".") {
			o.stdlib[site+" "+name] = true
			return
		}
		if entry := imp + "." + name + " (" + site + ")"; !slices.Contains(o.external, entry) {
			o.external = append(o.external, entry)
		}
	}
	switch {
	case u.Dynamic:
		o.value[site] = true
	case u.Import != "":
		if o.inRepo(u.Import) {
			return !o.has(u.Name, "type", "")
		}
		leaves(u.Import, u.Name)
	case u.Method:
		if u.RecvImport != "" && !o.inRepo(u.RecvImport) {
			name := u.Name
			if u.RecvType != "" {
				name = u.RecvType + "." + name
			}
			leaves(u.RecvImport, name)
			return false
		}
		if o.has(u.Name, "method", "") {
			return true
		}
		// No method of the repository has the name: a function field, or a
		// method of a type the source does not state.
		o.value[site] = true
	default:
		if types.Universe.Lookup(u.Name) != nil || o.has(u.Name, "type", "") {
			return false
		}
		if o.has(u.Name, "function", path.Dir(file)) {
			return true
		}
		o.value[site] = true
	}
	return false
}

// note is the one line that names what left the repository, "" for nothing.
func (o *outbound) note() string {
	var parts []string
	if n := len(o.external); n > 0 {
		s := "external: " + strings.Join(o.external[:min(n, externalShown)], ", ")
		if n > externalShown {
			s += fmt.Sprintf(" +%d more", n-externalShown)
		}
		parts = append(parts, s)
	}
	if n := len(o.stdlib); n > 0 {
		parts = append(parts, plural(n, "stdlib call"))
	}
	if n := len(o.value); n > 0 {
		sites := slices.SortedFunc(maps.Keys(o.value), func(a, b string) int {
			_, la := splitSite(a)
			_, lb := splitSite(b)
			return la - lb
		})
		parts = append(parts, fmt.Sprintf("%s through a value (%s)", plural(n, "call"), strings.Join(sites[:min(n, externalShown)], ", ")))
	}
	return strings.Join(parts, "; ")
}

func plural(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}

// outsideInterfaces are the standard library interfaces whose methods code
// outside the repository calls: the method, its signature, the interface and,
// when one method is not enough, the others the type must have.
var outsideInterfaces = map[string]struct {
	sig, iface string
	with       []string
}{
	"ServeHTTP":     {"(http.ResponseWriter,*http.Request)", "http.Handler", nil},
	"String":        {"()string", "fmt.Stringer", nil},
	"Error":         {"()string", "error", nil},
	"Format":        {"(fmt.State,rune)", "fmt.Formatter", nil},
	"Read":          {"([]byte)int,error", "io.Reader", nil},
	"Write":         {"([]byte)int,error", "io.Writer", nil},
	"Close":         {"()error", "io.Closer", nil},
	"MarshalJSON":   {"()[]byte,error", "json.Marshaler", nil},
	"UnmarshalJSON": {"([]byte)error", "json.Unmarshaler", nil},
	"MarshalText":   {"()[]byte,error", "encoding.TextMarshaler", nil},
	"UnmarshalText": {"([]byte)error", "encoding.TextUnmarshaler", nil},
	"Len":           {"()int", "sort.Interface", []string{"Less", "Swap"}},
	"Less":          {"(int,int)bool", "sort.Interface", []string{"Len", "Swap"}},
	"Swap":          {"(int,int)", "sort.Interface", []string{"Len", "Less"}},
}

// outsideNote says that seed may be called from outside the repository through
// a standard library interface, or "" when the source does not show it.
func (e *Engine) outsideNote(ctx context.Context, reads qnReads, qn string) (string, error) {
	el, ok, err := elementByQN(ctx, reads, qn)
	if err != nil || !ok || el.Language != "go" || el.ElementType != "method" || graph.IsInterfaceSpec(el) {
		return "", err
	}
	want, ok := outsideInterfaces[el.Name]
	if !ok || signatureOf(el.Content) != want.sig {
		return "", nil
	}
	dir, owner, _ := receiverOf(qn)
	for _, other := range want.with {
		els, err := e.st.FindExact(ctx, other)
		if err != nil {
			return "", err
		}
		if !slices.ContainsFunc(els, func(m store.Element) bool {
			d, o, ok := receiverOf(m.QualifiedName)
			return ok && d == dir && o == owner && m.Name == other
		}) {
			return "", nil
		}
	}
	return "may be called from outside the repository: " + want.iface, nil
}

// signatureOf is the parameter and result types of the function src declares,
// without names: "([]byte)int,error".
func signatureOf(src string) string {
	f, err := parser.ParseFile(token.NewFileSet(), "", "package p\n"+src, parser.SkipObjectResolution)
	if err != nil || len(f.Decls) == 0 {
		return ""
	}
	fn, ok := f.Decls[0].(*ast.FuncDecl)
	if !ok {
		return ""
	}
	list := func(fl *ast.FieldList) string {
		var out []string
		if fl != nil {
			for _, field := range fl.List {
				for range max(1, len(field.Names)) {
					out = append(out, types.ExprString(field.Type))
				}
			}
		}
		return strings.Join(out, ",")
	}
	return "(" + list(fn.Type.Params) + ")" + list(fn.Type.Results)
}

// unsearched says which files left out of the index hold one of names, "" for
// none.
func (e *Engine) unsearched(names []string, keep func(string) bool) (string, error) {
	if e.projectDir == "" {
		return "", nil
	}
	large, err := index.Oversize(e.projectDir)
	if err != nil {
		return "", err
	}
	return e.holding("not searched, too large to index: ", large, names, keep)
}

// unreliable are the stored lists of indexed files whose links an answer cannot
// rely on.
var unreliable = []struct {
	label string
	files func(context.Context, store.KVLister) ([]string, error)
}{
	{"not searched, not parsed: ", index.Unparsed},
	{"not searched, links cut at the edge cap: ", index.Cut},
}

// notSearched is unsearched and the listed unreliable files that hold one of
// names, one line each.
func (e *Engine) notSearched(ctx context.Context, names []string, keep func(string) bool) (string, error) {
	large, err := e.unsearched(names, keep)
	if err != nil || e.projectDir == "" {
		return large, err
	}
	lines := []string{large}
	for _, u := range unreliable {
		files, err := u.files(ctx, e.st)
		if err != nil {
			return "", err
		}
		line, err := e.holding(u.label, files, names, keep)
		if err != nil {
			return "", err
		}
		lines = append(lines, line)
	}
	return joinLines(lines), nil
}

// listedUnreliable names the unreliable files that keep accepts, "" for none.
func (e *Engine) listedUnreliable(ctx context.Context, keep func(string) bool) (string, error) {
	var lines []string
	for _, u := range unreliable {
		files, err := u.files(ctx, e.st)
		if err != nil {
			return "", err
		}
		lines = append(lines, someFiles(u.label, slices.DeleteFunc(files, func(f string) bool { return !keep(f) })))
	}
	return joinLines(lines), nil
}

func joinLines(lines []string) string {
	return strings.Join(slices.DeleteFunc(lines, func(l string) bool { return l == "" }), "\n")
}

// holding names, after label, the files keep accepts that hold one of names.
func (e *Engine) holding(label string, files, names []string, keep func(string) bool) (string, error) {
	if len(files) == 0 {
		return "", nil
	}
	quoted := make([]string, len(names))
	for i, name := range names {
		quoted[i] = regexp.QuoteMeta(name)
	}
	word := regexp.MustCompile(`\b(?:` + strings.Join(quoted, "|") + `)\b`)
	var hit []string
	for _, rel := range files {
		if !keep(rel) {
			continue
		}
		src, err := os.ReadFile(filepath.Join(e.projectDir, filepath.FromSlash(rel)))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		if word.Match(src) {
			hit = append(hit, rel)
		}
	}
	return someFiles(label, hit), nil
}

// someFiles is label and the first files, with a count of the others.
func someFiles(label string, files []string) string {
	if len(files) == 0 {
		return ""
	}
	s := label + strings.Join(files[:min(len(files), externalShown)], ", ")
	if len(files) > externalShown {
		s += fmt.Sprintf(" +%d more", len(files)-externalShown)
	}
	return s
}
