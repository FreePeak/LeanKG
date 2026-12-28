package core

// Who uses a Go struct field. Fields are not stored, so the answer is read from
// the working folder at query time: the field's declaration, then the lines that
// spell it in packages that can have a value of the type. Nothing is typed, so
// every such line is possible and the answer is never complete.

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/store"
)

// goFieldWalk answers callers for "Type.field", "pkg.Type.field" or
// "file::Type.field". It returns no walk and no error when symbol is not one,
// and an UnknownSymbolError that says what the type lacks.
func (e *Engine) goFieldWalk(ctx context.Context, out Relations, symbol string, keep func(string) bool, dirty []string) ([]*seedWalk, error) {
	file, name, qualified := strings.Cut(strings.TrimSpace(symbol), "::")
	if !qualified {
		file, name = "", file
	}
	parts := strings.Split(name, ".")
	if e.projectDir == "" || len(parts) < 2 || len(parts) > 3 || slices.ContainsFunc(parts, func(p string) bool { return !identifier.MatchString(p) }) {
		return nil, nil
	}
	pkg, typ, field := "", parts[len(parts)-2], parts[len(parts)-1]
	if len(parts) == 3 {
		pkg = parts[0]
	}
	named, err := e.st.FindNamed(ctx, typ)
	if err != nil {
		return nil, err
	}
	named = slices.DeleteFunc(named, func(el store.Element) bool {
		return el.Name != typ || el.ElementType != "type" || path.Ext(el.FilePath) != ".go" ||
			file != "" && el.FilePath != file && !strings.HasSuffix(el.FilePath, "/"+file) ||
			pkg != "" && path.Base(path.Dir(el.FilePath)) != pkg && e.packageName(el.FilePath) != pkg
	})
	if len(named) == 0 {
		return nil, nil
	}
	records, err := e.st.Files(ctx)
	if err != nil {
		return nil, err
	}
	// The working folder is read, so its new files count as well.
	for _, f := range dirty {
		if !slices.ContainsFunc(records, func(r store.FileRecord) bool { return r.Path == f }) {
			records = append(records, store.FileRecord{Path: f})
		}
	}
	read := func(file string) []byte {
		src, err := os.ReadFile(filepath.Join(e.projectDir, filepath.FromSlash(file)))
		if err != nil {
			return nil
		}
		return src
	}
	var fields []goField
	var missing []string
	var lacking store.Element
	for _, el := range named {
		f, has, ok := declaredField(el, read(el.FilePath), field)
		switch {
		case ok:
			fields = append(fields, f)
		case has != nil:
			missing, lacking = has, el
		}
	}
	if len(fields) == 0 {
		if missing == nil {
			return nil, nil
		}
		slices.SortStableFunc(missing, func(a, b string) int {
			return cmp.Compare(editDistance(strings.ToLower(a), strings.ToLower(field)), editDistance(strings.ToLower(b), strings.ToLower(field)))
		})
		return nil, &UnknownSymbolError{Symbol: symbol, said: fmt.Sprintf("%s is declared at %s:%d and has no field or method %s; nearest fields: %s",
			typ, lacking.FilePath, lacking.LineStart, field, strings.Join(missing[:min(len(missing), 5)], ", "))}
	}
	if len(fields) > answeredCandidates {
		for _, f := range fields {
			out.Candidates = append(out.Candidates, f.file+"::"+f.owner+"."+field)
		}
		return []*seedWalk{{out: out, done: true}}, nil
	}
	files := map[string][]string{} // package directory -> its Go files
	for _, r := range records {
		if strings.HasSuffix(r.Path, ".go") && filepath.IsLocal(filepath.FromSlash(r.Path)) {
			files[path.Dir(r.Path)] = append(files[path.Dir(r.Path)], r.Path)
		}
	}
	resolve, err := index.ImportDirs(e.projectDir, goDirsOf(records))
	if err != nil {
		return nil, err
	}
	var importers map[string][]string
	if token.IsExported(field) {
		importers = goImporters(ctx, files, resolve, read)
	}
	programs := index.ProgramsOf(ctx, e.st)
	var walks []*seedWalk
	for _, f := range fields {
		// An unexported field is named in its own directory only; an exported
		// one wherever the package is imported, or one that imports it is.
		dirs := []string{path.Dir(f.file)}
		seen := map[string]bool{dirs[0]: true}
		for i := 0; i < len(dirs); i++ {
			for _, d := range importers[dirs[i]] {
				if !seen[d] {
					seen[d], dirs = true, append(dirs, d)
				}
			}
		}
		found := map[string]string{}
		var mu sync.Mutex
		for _, dir := range dirs {
			sideBySide(ctx, len(files[dir]), func(i int) {
				file := files[dir][i]
				src := read(file)
				if !keep(file) || !bytes.Contains(src, []byte(field)) {
					return
				}
				lines := fieldLines(file, src, field, resolve)
				mu.Lock()
				defer mu.Unlock()
				if len(lines) == 0 || !programs.LinksSource(file, src, f.file) {
					return
				}
				text := strings.Split(string(src), "\n")
				for _, n := range lines {
					if n <= len(text) {
						found[file+":"+strconv.Itoa(n)] = cutSource(text[n-1])
					}
				}
			})
		}
		w := &seedWalk{out: out, missed: e.listSites(unresolvedSites{Unverified: true}, found)}
		w.out.Seed, w.out.Depth = f.file+"::"+f.owner+"."+field, 0
		w.out.Declared = f.file + ":" + strconv.Itoa(f.line) + " field " + f.owner + "." + field + " | " + f.source
		walks = append(walks, w)
	}
	return walks, ctx.Err()
}

// goField is the declaration of a field.
type goField struct {
	file, owner, source string
	line                int
}

// declaredField finds field name in the struct type el declares. has is the
// fields of a struct that declares no such member itself and embeds nothing.
func declaredField(el store.Element, src []byte, name string) (f goField, has []string, ok bool) {
	fset := token.NewFileSet()
	a, _ := parser.ParseFile(fset, el.FilePath, src, parser.SkipObjectResolution)
	if a == nil {
		return f, nil, false
	}
	embeds := false
	ast.Inspect(a, func(n ast.Node) bool {
		t, is := n.(*ast.TypeSpec)
		if !is || t.Name.Name != el.Name || fset.PositionFor(t.Pos(), false).Line < el.LineStart {
			return !ok
		}
		st, is := t.Type.(*ast.StructType)
		if !is || ok || fset.PositionFor(t.Pos(), false).Line > el.LineEnd {
			return false
		}
		for _, field := range st.Fields.List {
			ids := field.Names
			if len(ids) == 0 {
				embeds = true
				ids = []*ast.Ident{{Name: embeddedName(field.Type), NamePos: field.Pos()}}
			}
			for _, id := range ids {
				if has = append(has, id.Name); id.Name == name && !ok {
					line := fset.PositionFor(id.Pos(), false).Line
					f, ok = goField{el.FilePath, el.Name, cutSource(strings.Split(string(src), "\n")[line-1]), line}, true
				}
			}
		}
		return false
	})
	// A method is a member, and an embedded type may hold the name.
	if ok || embeds || bytes.Contains(src, []byte(") "+name+"(")) {
		has = nil
	}
	return f, has, ok
}

// goImporters is, for each package directory, the directories that import it.
func goImporters(ctx context.Context, files map[string][]string, resolve func(string) (string, bool), read func(string) []byte) map[string][]string {
	out := map[string][]string{}
	var mu sync.Mutex
	for dir, list := range files {
		sideBySide(ctx, len(list), func(i int) {
			// Of a file that does not parse, the imports read so far count.
			a, _ := parser.ParseFile(token.NewFileSet(), list[i], read(list[i]), parser.ImportsOnly)
			if a == nil {
				return
			}
			for _, s := range a.Imports {
				spec, _ := strconv.Unquote(s.Path.Value)
				if to, ok := resolve(spec); ok {
					mu.Lock()
					out[to] = append(out[to], dir)
					mu.Unlock()
				}
			}
		})
	}
	return out
}

// fieldLines is the lines of a file that may use a field called name: a selector
// of it, or a key of a literal. A name of an imported package is neither, and a
// literal of a type from outside the project has no field of the project.
func fieldLines(file string, src []byte, name string, resolve func(string) (string, bool)) []int {
	fset := token.NewFileSet()
	a, _ := parser.ParseFile(fset, file, src, 0)
	if a == nil {
		return nil
	}
	imported := map[string]string{}
	for _, s := range a.Imports {
		p, _ := strconv.Unquote(s.Path.Value)
		as := index.DefaultPackageName(p)
		if s.Name != nil {
			as = s.Name.Name
		}
		imported[as] = p
	}
	// packageOf is the import that x.Sel names a member of, "" for none.
	packageOf := func(e ast.Expr) string {
		if sel, is := e.(*ast.SelectorExpr); is {
			if x, is := sel.X.(*ast.Ident); is && x.Obj == nil {
				return imported[x.Name]
			}
		}
		return ""
	}
	var lines []int
	at := func(n ast.Node) { lines = append(lines, fset.PositionFor(n.Pos(), false).Line) }
	ast.Inspect(a, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.SelectorExpr:
			if n.Sel.Name == name && packageOf(n) == "" {
				at(n.Sel)
			}
		case *ast.CompositeLit:
			if p := packageOf(n.Type); p != "" {
				if _, ours := resolve(p); !ours {
					return true
				}
			}
			for _, elt := range n.Elts {
				kv, is := elt.(*ast.KeyValueExpr)
				if !is {
					continue
				}
				if key, is := kv.Key.(*ast.Ident); is && key.Name == name {
					if _, isMap := n.Type.(*ast.MapType); !isMap {
						at(key)
					}
				}
			}
		}
		return true
	})
	slices.Sort(lines)
	return slices.Compact(lines)
}
