package core

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const truthModule = "example.org/depot"

// truthMisses are true callers LeanKG does not report yet: it does not type the
// variable of a range over a slice parameter.
var truthMisses = map[string][]string{
	"depot/depot.go::Parcel.Heavy": {"dock/dock.go::Sort"},
}

// truthChecker type-checks the sample module of testdata/callers with
// go/types. The sample imports no standard library package.
type truthChecker struct {
	fset  *token.FileSet
	files map[string][]*ast.File // package path (external tests end in _test)
	pkgs  map[string]*types.Package
	info  *types.Info
}

func (c *truthChecker) Import(p string) (*types.Package, error) {
	if pkg := c.pkgs[p]; pkg != nil {
		return pkg, nil
	}
	pkg, err := (&types.Config{Importer: c}).Check(p, c.fset, c.files[p], c.info)
	c.pkgs[p] = pkg
	return pkg, err
}

// declName is the caller name of a top-level declaration, as LeanKG writes it.
func declName(d ast.Decl) string {
	switch d := d.(type) {
	case *ast.FuncDecl:
		if d.Recv == nil {
			return d.Name.Name
		}
		recv := d.Recv.List[0].Type
		if star, ok := recv.(*ast.StarExpr); ok {
			recv = star.X
		}
		return types.ExprString(recv) + "." + d.Name.Name
	case *ast.GenDecl:
		switch s := d.Specs[0].(type) {
		case *ast.ValueSpec:
			return s.Names[0].Name
		case *ast.TypeSpec:
			return s.Name.Name
		}
	}
	return ""
}

// callers is the type checker's answer: every top-level declaration that uses
// obj. Left out: the declaration of obj itself (recursion) and, for a type, its
// own methods. A method also counts the uses of an interface method that its
// receiver implements.
func (c *truthChecker) callers(obj types.Object, name string) []string {
	targets := map[types.Object]bool{obj: true}
	if fn, ok := obj.(*types.Func); ok {
		if recv := fn.Type().(*types.Signature).Recv(); recv != nil {
			for _, o := range c.info.Defs {
				tn, ok := o.(*types.TypeName)
				if !ok {
					continue
				}
				iface, ok := tn.Type().Underlying().(*types.Interface)
				if !ok || !types.Implements(recv.Type(), iface) {
					continue
				}
				for i := range iface.NumMethods() {
					if m := iface.Method(i); m.Name() == fn.Name() {
						targets[m] = true
					}
				}
			}
		}
	}
	found := map[string]bool{}
	for _, files := range c.files {
		for _, f := range files {
			rel := c.fset.Position(f.Pos()).Filename
			for _, d := range f.Decls {
				caller := declName(d)
				if caller == "" || caller == name {
					continue
				}
				if _, isType := obj.(*types.TypeName); isType && strings.HasPrefix(caller, name+".") {
					continue
				}
				ast.Inspect(d, func(n ast.Node) bool {
					if id, ok := n.(*ast.Ident); ok && targets[c.info.Uses[id]] {
						found[rel+"::"+caller] = true
					}
					return true
				})
			}
		}
	}
	return slices.Sorted(maps.Keys(found))
}

// TestCallersMatchTypeChecker indexes the sample module and compares the
// callers answer of every listed symbol with go/types.
func TestCallersMatchTypeChecker(t *testing.T) {
	t.Setenv("LEANKG_HOME", t.TempDir())
	dir := t.TempDir()
	c := &truthChecker{fset: token.NewFileSet(), files: map[string][]*ast.File{},
		pkgs: map[string]*types.Package{},
		info: &types.Info{Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}}}
	write := func(rel string, src []byte) {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, src, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", []byte("module "+truthModule+"\n\ngo 1.24\n"))
	sample := os.DirFS(filepath.Join("testdata", "callers"))
	err := fs.WalkDir(sample, ".", func(rel string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		src, err := fs.ReadFile(sample, rel)
		if err != nil {
			return err
		}
		write(rel, src)
		f, err := parser.ParseFile(c.fset, rel, src, 0)
		if err != nil {
			return err
		}
		pkg := truthModule + "/" + path.Dir(rel)
		if strings.HasSuffix(f.Name.Name, "_test") {
			pkg += "_test"
		}
		c.files[pkg] = append(c.files[pkg], f)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range slices.Sorted(maps.Keys(c.files)) {
		if _, err := c.Import(p); err != nil {
			t.Fatalf("type check %s: %v", p, err)
		}
	}

	e := engineAt(t, dir)
	if _, err := e.Import(context.Background(), ImportRequest{Action: "repo", Path: "."}); err != nil {
		t.Fatal(err)
	}
	for _, sym := range []struct{ pkg, typ, name string }{
		{"depot", "", "limit"},
		{"depot", "", "Parcel"},
		{"depot", "", "Count"},
		{"depot", "", "Weigh"},
		{"depot", "Parcel", "Heavy"},
		{"depot", "Cart", "Carry"},
		{"dock", "", "Load"},
		{"dock", "", "Night"},
	} {
		scope := c.pkgs[truthModule+"/"+sym.pkg].Scope()
		name := sym.name
		obj := scope.Lookup(sym.name)
		if sym.typ != "" {
			name = sym.typ + "." + sym.name
			obj, _, _ = types.LookupFieldOrMethod(scope.Lookup(sym.typ).Type(), true, scope.Lookup(sym.typ).Pkg(), sym.name)
		}
		seed := sym.pkg + "/" + sym.pkg + ".go::" + name
		want := c.callers(obj, name)
		if len(want) == 0 {
			t.Fatalf("%s: the type checker finds no caller, so the case checks nothing", seed)
		}
		want = slices.DeleteFunc(want, func(q string) bool { return slices.Contains(truthMisses[seed], q) })
		got := slices.Clone(callerAnswer(t, e, seed)["callers"].([]string))
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("callers of %s\n got: %q\nwant: %q", seed, got, want)
		}
	}
}
