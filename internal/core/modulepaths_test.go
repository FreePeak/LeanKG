package core_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/core"
	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/store"
)

// samePath adds to files a module ex.com/m in each of dirs, with its own lib
// and its own user of it.
func samePath(files map[string]string, dirs ...string) map[string]string {
	for _, m := range dirs {
		files[m+"/go.mod"] = "module ex.com/m\n\ngo 1.24\n"
		files[m+"/lib/k.go"] = "package lib\n\ntype K struct{ N int }\n\nfunc Get() int { return 1 }\n"
		files[m+"/use/u.go"] = "package use\n\nimport \"ex.com/m/lib\"\n\nfunc F(k lib.K) int { return lib.Get() + k.N }\n"
	}
	return files
}

const outsideUser = "package out\n\nimport \"ex.com/m/lib\"\n\nfunc F(k lib.K) int { return lib.Get() }\n"

// askUses asks the uses of the function and the type of the lib of dir m, and
// what a change of the function reaches.
func askUses(t *testing.T, e *core.Engine, m string, has, lacks []string) {
	t.Helper()
	for _, ask := range [][2]string{{"callers", "Get"}, {"impact", "Get"}, {"callers", "K"}} {
		q := m + "/lib/k.go::" + ask[1]
		text := compactText(t, e, core.QueryRequest{Action: ask[0], Query: q})
		for _, s := range has {
			if !strings.Contains(text, s) {
				t.Errorf("%s %s: missing %q:\n%s", ask[0], q, s, text)
			}
		}
		for _, s := range lacks {
			if strings.Contains(text, s) {
				t.Errorf("%s %s: unwanted %q:\n%s", ask[0], q, s, text)
			}
		}
	}
}

// An import is the package of the module that writes it.
func TestGoUsesTwoModulesOfOnePath(t *testing.T) {
	e := indexed(t, samePath(map[string]string{}, "m1", "m2"))
	askUses(t, e, "m1", []string{"m1/use/u.go", "complete"}, []string{"m2/"})
	askUses(t, e, "m2", []string{"m2/use/u.go", "complete"}, []string{"m1/"})
}

// From outside both the path names either: nothing is certain there.
func TestGoUsesEitherModule(t *testing.T) {
	e := indexed(t, samePath(map[string]string{
		"go.mod":   "module ex.com/root\n\ngo 1.24\n",
		"out/o.go": outsideUser,
	}, "m1", "m2"))
	for _, m := range []string{"m1", "m2"} {
		askUses(t, e, m, []string{m + "/use/u.go", "out/o.go:5", "possible", "not verified"}, []string{"complete"})
	}
}

// A module inside another has its own tree, of one path too.
func TestGoUsesNestedModuleOfOnePath(t *testing.T) {
	e := indexed(t, samePath(map[string]string{}, "m1", "m1/sub"))
	askUses(t, e, "m1", []string{"m1/use/u.go", "complete"}, []string{"m1/sub/"})
	askUses(t, e, "m1/sub", []string{"m1/sub/use/u.go", "complete"}, []string{"m1/use/"})
}

// A replace of the importing module's go.mod says which directory it means.
func TestGoUsesReplaceOfOnePath(t *testing.T) {
	e := indexed(t, samePath(map[string]string{
		"app/go.mod":   "module ex.com/app\n\ngo 1.24\n\nrequire ex.com/m v0.0.0\n\nreplace ex.com/m => ../m2\n",
		"app/out/o.go": outsideUser,
	}, "m1", "m2"))
	askUses(t, e, "m1", []string{"m1/use/u.go", "complete"}, []string{"app/", "m2/"})
	askUses(t, e, "m2", []string{"m2/use/u.go", "app/out/o.go", "complete"}, []string{"m1/", "possible"})
}

// go.work is not read for linking: a module of the workspace that requires the
// path without a replace stays open, and the modules of that path do not.
func TestGoUsesWorkspaceOfOnePath(t *testing.T) {
	e := indexed(t, samePath(map[string]string{
		"go.work":      "go 1.24\n\nuse (\n\t./app\n\t./m1\n)\n",
		"app/go.mod":   "module ex.com/app\n\ngo 1.24\n",
		"app/out/o.go": outsideUser,
	}, "m1", "m2"))
	askUses(t, e, "m1", []string{"m1/use/u.go", "app/out/o.go:5", "not verified"}, []string{"m2/", "complete"})
	askUses(t, e, "m2", []string{"m2/use/u.go", "not verified"}, []string{"m1/", "complete"})
}

// One module reads as before.
func TestGoUsesOneModule(t *testing.T) {
	files := samePath(map[string]string{}, "m1")
	files["m1/more/o.go"] = strings.Replace(outsideUser, "package out", "package more", 1)
	askUses(t, indexed(t, files), "m1", []string{"m1/use/u.go", "m1/more/o.go", "complete"}, []string{"possible", "not verified"})
}

// A second module of the path, added after the first index, opens the links the
// first run made from outside both.
func TestGoUsesModuleOfOnePathAdded(t *testing.T) {
	ctx, dir := context.Background(), t.TempDir()
	st, err := store.OpenBackend(ctx, store.OpenOptions{DBPath: filepath.Join(t.TempDir(), "s.db"), Mode: store.RW})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	run := func(files map[string]string) {
		for name, src := range files {
			if err := os.MkdirAll(filepath.Join(dir, filepath.Dir(name)), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := index.IndexDir(ctx, st, dir); err != nil {
			t.Fatal(err)
		}
	}
	run(samePath(map[string]string{"go.mod": "module ex.com/root\n\ngo 1.24\n", "out/o.go": outsideUser}, "m1"))
	run(samePath(map[string]string{}, "m2"))
	e := core.New(st, core.Options{ProjectDir: dir})
	if err := e.RefreshInventory(ctx); err != nil {
		t.Fatal(err)
	}
	askUses(t, e, "m1", []string{"m1/use/u.go", "out/o.go:5", "possible", "not verified"}, []string{"complete"})
}
