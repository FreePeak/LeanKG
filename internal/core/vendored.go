package core

import (
	"bytes"
	"context"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/pathguard"
	"github.com/FreePeak/LeanKG/internal/store"
)

// The index leaves vendor directories out, so before an answer about Go says
// complete, their files are read for users of what it is about. A file counts
// only when it imports a package of the project, which a dependency of a project
// cannot but where the project is what it depends on, as the standard library is.

// vendorTree is the Go files below the vendor directories of the project.
type vendorTree struct {
	files   []string
	paths   func(dir string) ([]string, bool) // go.mod's import paths
	project map[string]bool                   // of every package of the project
	unknown bool                              // go.mod does not say all of them
	lost    *notRead                          // what could not be searched
	goDirs  map[string]bool                   // of the project
}

// vendorTree is empty, and costs a stat per directory, where nothing is vendored.
func (e *Engine) vendorTree(ctx context.Context, keep func(string) bool) (vendorTree, error) {
	out := vendorTree{lost: &notRead{}}
	if e.projectDir == "" {
		return out, nil
	}
	records, err := e.st.Files(ctx)
	if err != nil {
		return out, err
	}
	goDirs := goDirsOf(records)
	out.goDirs = goDirs
	at := func(rel string) string { return filepath.Join(e.projectDir, filepath.FromSlash(rel)) }
	seen := map[string]bool{}
	for _, dir := range slices.Collect(maps.Keys(goDirs)) {
		for ; !seen[dir]; dir = path.Dir(dir) {
			seen[dir] = true
			folder := path.Join(dir, "vendor")
			if err := pathguard.CheckDir(e.projectDir, folder); err != nil {
				out.lost.add(folder, err)
				continue
			}
			_ = filepath.WalkDir(at(folder), func(p string, d fs.DirEntry, err error) error {
				if err != nil {
					out.lost.add(e.below(p), err)
					return nil
				}
				name := d.Name()
				if d.Type()&fs.ModeSymlink != 0 && !strings.HasSuffix(name, ".go") {
					if st, err := os.Stat(p); err == nil && st.IsDir() {
						out.lost.add(e.below(p), pathguard.ErrLink)
					}
					return nil
				}
				if d.IsDir() {
					if name == "testdata" || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") {
						return filepath.SkipDir
					}
					return nil
				}
				if rel, err := filepath.Rel(e.projectDir, p); err == nil && strings.HasSuffix(name, ".go") && keep(filepath.ToSlash(rel)) {
					out.files = append(out.files, filepath.ToSlash(rel))
				}
				return nil
			})
		}
	}
	if len(out.files) == 0 {
		return out, nil
	}
	if out.paths, err = index.LoadGoImportPaths(e.projectDir, goDirs); err != nil {
		return out, err
	}
	out.project = map[string]bool{}
	for dir := range goDirs {
		paths, known := out.paths(dir)
		out.unknown = out.unknown || !known
		for _, p := range paths {
			out.project[p] = true
		}
	}
	return out, ctx.Err()
}

// below is p, a path under the project folder, as the index names it.
func (e *Engine) below(p string) string {
	rel, err := filepath.Rel(e.projectDir, p)
	if err != nil {
		return filepath.Base(p)
	}
	return filepath.ToSlash(rel)
}

// note says what of the tree could not be searched.
func (tree vendorTree) note() string {
	if tree.lost == nil {
		return ""
	}
	return tree.lost.note()
}

// read calls visit, side by side, with every file that holds one of names and
// can be built with one of the declaring files, and with whether it imports a
// package of the project.
func (e *Engine) read(ctx context.Context, tree vendorTree, declaring, names []string, visit func(file string, src []byte, specs []string, ofProject bool)) error {
	programs := index.ProgramsOf(ctx, e.st)
	programs.Seal(nil, declaring)
	sideBySide(ctx, len(tree.files), func(i int) {
		file := tree.files[i]
		src, err := e.readFile(file)
		tree.lost.add(file, err)
		if err != nil || !slices.ContainsFunc(declaring, func(to string) bool { return programs.LinksSource(file, src, to) }) {
			return
		}
		// Of a file that does not parse, the imports read so far count.
		f, _ := parser.ParseFile(token.NewFileSet(), file, src, parser.ImportsOnly)
		if f == nil {
			return
		}
		var specs []string
		ofProject := tree.unknown
		for _, s := range f.Imports {
			if p, err := strconv.Unquote(s.Path.Value); err == nil {
				specs, ofProject = append(specs, p), ofProject || tree.project[p]
			}
		}
		if slices.ContainsFunc(names, func(n string) bool { return bytes.Contains(src, []byte(n)) }) {
			visit(file, src, specs, ofProject)
		} else if ofProject {
			visit(file, nil, specs, ofProject)
		}
	})
	return ctx.Err()
}

// declOf is the package-level declaration el as a vendored file would name it,
// false where no other package can.
func (e *Engine) declOf(tree vendorTree, el store.Element) (namedGoType, bool) {
	t := namedGoType{name: el.Name, dir: path.Dir(el.FilePath), value: el.ElementType != "type"}
	pkg, err := e.packageClause(el.FilePath)
	tree.lost.add(el.FilePath, err)
	t.pkg = pkg
	t.paths, _ = tree.paths(t.dir)
	return t, t.pkg != "" && t.pkg != "main" && !strings.HasSuffix(el.FilePath, "_test.go")
}

// namedIn reports that the vendored file may name t through its package.
func (tree vendorTree) namedIn(t namedGoType, file string, src []byte, specs []string) bool {
	// Without go.mod only the end of a path tells the package.
	imported := slices.ContainsFunc(specs, func(s string) bool {
		return slices.Contains(t.paths, s) || tree.unknown && t.imports(s)
	})
	if !imported || !bytes.Contains(src, []byte(t.name)) {
		return false
	}
	lines, ok := t.lines(file, src, nil)
	return !ok || len(lines) > 0
}

// vendoredUsers names the vendored files that may use one of targets, "" for
// none.
func (e *Engine) vendoredUsers(ctx context.Context, targets []string, keep func(string) bool) (string, error) {
	tree, err := e.vendorTree(ctx, keep)
	if err != nil || len(tree.files) == 0 {
		return tree.note(), err
	}
	reads := e.graphReads()
	var decls []namedGoType
	var names, declaring []string
	methods := map[string]bool{}
	for _, qn := range targets {
		el, ok, err := elementByQN(ctx, reads, qn)
		if err != nil {
			return "", err
		}
		if !ok || path.Ext(el.FilePath) != ".go" || el.ElementType == "file" {
			continue
		}
		t, importable := e.declOf(tree, el)
		switch {
		case !importable:
			continue
		case el.ElementType == "method":
			methods[el.Name] = true
		default:
			decls = append(decls, t)
		}
		names, declaring = append(names, el.Name), append(declaring, el.FilePath)
	}
	if len(names) == 0 {
		return tree.note(), nil
	}
	var mu sync.Mutex
	var hit []string
	err = e.read(ctx, tree, declaring, names, func(file string, src []byte, specs []string, ofProject bool) {
		found := slices.ContainsFunc(decls, func(t namedGoType) bool { return tree.namedIn(t, file, src, specs) })
		// The receiver of a method is not typed: any value may be a target's.
		if !found && ofProject && len(methods) > 0 && src != nil {
			uses, err := index.GoUses(src)
			found = err != nil || slices.ContainsFunc(uses, func(u index.GoUse) bool { return u.Method && methods[u.Name] })
		}
		if found {
			mu.Lock()
			defer mu.Unlock()
			hit = append(hit, file)
		}
	})
	slices.Sort(hit)
	return joinLines([]string{someFiles("not searched, vendored code that uses it: ", hit), tree.note()}), err
}

// vendoredImplementers names the vendored files that may hold an implementer of
// iface: they name it, declare all of its methods in one package, or embed it or
// a listed implementer. "" for none.
func (e *Engine) vendoredImplementers(ctx context.Context, iface store.Element, methods []string, listed []store.Element) (string, error) {
	tree, err := e.vendorTree(ctx, func(string) bool { return true })
	if err != nil || len(tree.files) == 0 {
		return tree.note(), err
	}
	t, importable := e.declOf(tree, iface)
	embeddable := map[string]bool{iface.Name: true}
	for _, el := range listed {
		embeddable[el.Name] = true
	}
	names := slices.Concat(methods, slices.Collect(maps.Keys(embeddable)))
	// An unexported method can be had from another package only by embedding.
	structural := !slices.ContainsFunc(methods, func(m string) bool { return !token.IsExported(m) })
	// Such a method that iface declares itself is had only from its package, so
	// by vendored code that imports the project or is a copy of it.
	modules, said := e.modulePaths(tree)
	_, known := tree.paths(path.Dir(iface.FilePath))
	sealed := !structural && known && said && e.declaresUnexported(iface)
	reaches := slices.ContainsFunc(tree.files, func(file string) bool {
		return within(modules, path.Dir(file[strings.LastIndex("/"+file, "/vendor/")+len("vendor/"):]))
	})
	var mu sync.Mutex
	var hit []string
	projects := false
	declared := map[string]map[string][]string{} // package dir, method -> files
	err = e.read(ctx, tree, []string{iface.FilePath}, names, func(file string, src []byte, specs []string, ofProject bool) {
		found := importable && tree.namedIn(t, file, src, specs)
		var has []string
		if src != nil {
			if f, _ := parser.ParseFile(token.NewFileSet(), file, src, parser.SkipObjectResolution); f != nil {
				ast.Inspect(f, func(n ast.Node) bool {
					switch n := n.(type) {
					case *ast.FuncDecl:
						if n.Recv != nil && slices.Contains(methods, n.Name.Name) {
							has = append(has, n.Name.Name)
						}
					case *ast.StructType:
						for _, field := range n.Fields.List {
							if len(field.Names) == 0 && embeddable[embeddedName(field.Type)] {
								found = found || ofProject
							}
						}
					}
					return true
				})
			}
		}
		mu.Lock()
		defer mu.Unlock()
		projects = projects || ofProject
		reaches = reaches || slices.ContainsFunc(specs, func(s string) bool { return within(modules, s) })
		if found {
			hit = append(hit, file)
		}
		dir := path.Dir(file)
		for _, m := range has {
			if declared[dir] == nil {
				declared[dir] = map[string][]string{}
			}
			declared[dir][m] = append(declared[dir][m], file)
		}
	})
	if projects && structural {
		for _, has := range declared {
			if len(has) == len(methods) {
				for _, files := range has {
					hit = append(hit, files...)
				}
			}
		}
	}
	if sealed && !reaches {
		hit = nil
	}
	slices.Sort(hit)
	return joinLines([]string{someFiles("vendored code is not indexed and may implement it: ", slices.Compact(hit)), tree.note()}), err
}

// modulePaths is the import paths of the project's packages and of the
// directories above them, so of its modules. said is false where a go.mod gives
// none for its directory: it was not read, names nothing or is replaced.
func (e *Engine) modulePaths(tree vendorTree) (paths map[string]bool, said bool) {
	paths, said = map[string]bool{}, true
	for dir := range tree.goDirs {
		for ; ; dir = path.Dir(dir) {
			of, known := tree.paths(dir)
			for _, p := range of {
				paths[p] = true
			}
			if !known {
				_, err := os.Lstat(filepath.Join(e.projectDir, filepath.FromSlash(dir), "go.mod"))
				said = said && errors.Is(err, fs.ErrNotExist)
			}
			if dir == "." {
				break
			}
		}
	}
	return paths, said
}

// within reports that spec is one of paths or below one.
func within(paths map[string]bool, spec string) bool {
	for ; spec != "." && spec != "/"; spec = path.Dir(spec) {
		if paths[spec] {
			return true
		}
	}
	return false
}

// declaresUnexported reports that iface's own declaration holds a method that no
// other package can declare.
func (e *Engine) declaresUnexported(iface store.Element) (found bool) {
	src, err := e.readFile(iface.FilePath)
	if err != nil {
		return false
	}
	f, err := parser.ParseFile(token.NewFileSet(), iface.FilePath, src, parser.SkipObjectResolution)
	if err != nil {
		return false
	}
	ast.Inspect(f, func(n ast.Node) bool {
		if t, ok := n.(*ast.TypeSpec); ok && t.Name.Name == iface.Name {
			if i, ok := t.Type.(*ast.InterfaceType); ok {
				found = slices.ContainsFunc(i.Methods.List, func(m *ast.Field) bool { return len(m.Names) > 0 && !m.Names[0].IsExported() })
			}
		}
		_, local := n.(*ast.FuncDecl)
		return !local
	})
	return found
}
