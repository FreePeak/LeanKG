package index

import (
	"fmt"
	"strings"
	"testing"
)

// tsFixture is a project of the files given, all of them loaded.
func tsFixture(files map[string]string) *tsProject {
	langs := map[string]string{}
	for rel := range files {
		if strings.HasSuffix(rel, ".ts") {
			langs[rel] = "ts"
		}
	}
	p := newTSProject(func(rel string) ([]byte, bool) {
		src, ok := files[rel]
		return []byte(src), ok
	}, langs)
	for rel := range langs {
		p.module(rel)
	}
	return p
}

func TestBarrelExportAsksTheStarThatDeclaresTheName(t *testing.T) {
	files := map[string]string{
		"sub.ts":  "export * from './deep'\n",
		"deep.ts": "export function y() {}\n",
		"a.ts":    "export function x() {}\nexport function y() {}\n",
		"b.ts":    "export function x() {}\nexport function z() {}\nexport interface T {}\n",
		"cut.ts":  "export function k() {}\nfunction f() {\n",
	}
	stars := "export * from './sub'\nexport * from './a'\nexport * from './b'\n"
	for _, c := range []struct {
		extra, name, file string
		open              bool
	}{
		{name: "x", file: "a.ts"},
		{name: "y", file: "deep.ts"},
		{name: "z", file: "b.ts"},
		{name: typeSpace + "T", file: "sym"},
		{name: "none"},
		{extra: "export * from './gone'\n", name: "none", open: true},
		{extra: "export * from './cut'\n", name: "none", open: true},
		{extra: "export * from './cut'\n", name: "k", file: "cut.ts"},
		{extra: "export * from './cut'\n", name: "z", file: "b.ts"},
	} {
		files["barrel.ts"] = c.extra + stars
		p := tsFixture(files)
		v := p.export(p.module("barrel.ts"), c.name, 0)
		file := ""
		if v.mod != nil {
			file = v.mod.rel
		} else if v.sym != "" {
			file = "sym" // an interface is a name and no definition
		}
		if file != c.file || v.open != c.open {
			t.Errorf("%q with %q: from %q open %v, want %q open %v", c.name, c.extra, file, v.open, c.file, c.open)
		}
	}
}

func TestBarrelExportIsLinear(t *testing.T) {
	assertLinear(t, 400, func(n int) func() {
		files := map[string]string{}
		var barrel strings.Builder
		for i := range n {
			files[fmt.Sprintf("f%d.ts", i)] = fmt.Sprintf("export function v%d() {}\n", i)
			fmt.Fprintf(&barrel, "export * from './f%d'\n", i)
		}
		files["barrel.ts"] = barrel.String()
		p := tsFixture(files)
		m := p.module("barrel.ts")
		return func() {
			for i := range n {
				if v := p.export(m, fmt.Sprintf("v%d", i), 0); !v.isDef() {
					t.Fatalf("v%d is not found", i)
				}
			}
		}
	})
}
