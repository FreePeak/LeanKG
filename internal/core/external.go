package core

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"io/fs"
	"maps"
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
			els, o.lookupErr = e.st.FindNamed(ctx, name)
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
	return OneLine(strings.Join(parts, "; "))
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
	if !ok {
		return "", nil
	}
	withText, err := reads.withText(ctx, el.FilePath)
	if err != nil {
		return "", err
	}
	if el, _ = graph.ExactQN(withText, qn); signatureOf(el.Content) != want.sig {
		return "", nil
	}
	dir, owner, _ := receiverOf(qn)
	for _, other := range want.with {
		els, err := e.st.FindNamed(ctx, other)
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

// markupCode is what makes an HTML page or template run a name: a script, a
// binding, a handler or a block of a framework. A page of prose has none.
var markupCode = regexp.MustCompile(`(?i)<script|\{\{|[(\[*#][\w.-]+[)\]]*="|\son\w+=|@(if|for|switch|let|defer)\b`)

func runsCode(rel string, src []byte) bool {
	ext := filepath.Ext(rel)
	return ext != ".html" && ext != ".htm" || markupCode.Match(src)
}

// unsearched says which files left out of the index hold one of names, "" for
// none.
func (e *Engine) unsearched(ctx context.Context, names []string, keep func(string) bool) (string, error) {
	if e.projectDir == "" {
		return "", nil
	}
	words := e.words()
	large, err := index.Oversize(e.projectDir, words.Dir) // holding saves what it learns
	if err != nil {
		return "", err
	}
	return e.holding(ctx, "not searched, too large to index: ", large, names, keep)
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
	large, err := e.unsearched(ctx, names, keep)
	if err != nil || e.projectDir == "" {
		return large, err
	}
	lines := []string{large}
	for _, u := range unreliable {
		files, err := u.files(ctx, e.st)
		if err != nil {
			return "", err
		}
		line, err := e.holding(ctx, u.label, files, names, keep)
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
func (e *Engine) holding(ctx context.Context, label string, files, names []string, keep func(string) bool) (string, error) {
	words := e.words()
	defer words.Save()
	if len(files) == 0 {
		return "", nil
	}
	quoted := make([]string, len(names))
	for i, name := range names {
		quoted[i] = regexp.QuoteMeta(name)
	}
	word := regexp.MustCompile(`\b(?:` + strings.Join(quoted, "|") + `)\b`)
	// A project may have thousands of pages, so they are read side by side and
	// only one that spells a name is matched.
	spelt := make([]bool, len(files))
	failed := make([]error, len(files))
	sideBySide(ctx, len(files), func(i int) {
		if !keep(files[i]) {
			return
		}
		src, skip, err := words.Read(files[i], names)
		if skip || errors.Is(err, fs.ErrNotExist) {
			return // it spells none, or is gone since it was listed
		}
		failed[i] = err
		has := func(name string) bool { return bytes.Contains(src, []byte(name)) }
		spelt[i] = slices.ContainsFunc(names, has) && word.Match(src) && runsCode(files[i], src)
	})
	if err := ctx.Err(); err != nil {
		return "", err
	}
	var hit []string
	var lost notRead
	for i, rel := range files {
		lost.add(rel, failed[i])
		if spelt[i] {
			hit = append(hit, rel)
		}
	}
	return joinLines([]string{someFiles(label, hit), lost.note()}), nil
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
	return OneLine(s)
}

// seedNote is what an answer about callers of qn has to add: that code outside
// the repository may call it, or that other builds declare it elsewhere.
// byFramework says that a framework calls qn: no caller in the repository is
// then not "no caller".
func (e *Engine) seedNote(ctx context.Context, reads qnReads, qn string) (note string, byFramework bool, err error) {
	note, err = e.outsideNote(ctx, reads, qn)
	if err != nil {
		return "", false, err
	}
	el, ok, err := elementByQN(ctx, reads, qn)
	if err == nil && ok && el.ElementType == "method" && index.IsScriptPath(el.FilePath) && e.projectDir != "" {
		if by := index.NewTSScan(e.projectDir, []string{el.FilePath}).FrameworkCall(el.FilePath, qn); by != "" {
			return "the framework calls it through " + OneLine(by), true, nil
		}
	}
	if err != nil || !ok || el.Language != "go" || graph.IsInterfaceSpec(el) {
		return note, false, err
	}
	same, err := e.st.FindNamed(ctx, el.Name)
	if err != nil {
		return "", false, err
	}
	_, owner, _ := receiverOf(qn)
	programs, variants := index.ProgramsOf(ctx, e.st), 1
	for _, other := range same {
		if _, o, _ := receiverOf(other.QualifiedName); o == owner && other.Name == el.Name &&
			other.ElementType == el.ElementType && programs.Variant(el.FilePath, other.FilePath) {
			variants++
		}
	}
	if variants > 1 {
		note = strings.TrimPrefix(note+fmt.Sprintf("\none of %d build variants of %s", variants, el.Name), "\n")
	}
	return note, false, nil
}
