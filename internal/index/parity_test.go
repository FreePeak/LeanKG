package index

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/store"
)

// graphOf is every element and edge of a store, one line each.
func graphOf(t *testing.T, st store.Backend) []string {
	t.Helper()
	ctx := context.Background()
	els, err := st.Elements(ctx)
	if err != nil {
		t.Fatal(err)
	}
	rels, err := st.RelationshipsAll(ctx, 1_000_000)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, v := range els {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, string(b))
	}
	for _, v := range rels {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, string(b))
	}
	slices.Sort(out)
	return out
}

func parityStore(t *testing.T) store.Backend {
	t.Helper()
	st, err := store.OpenBackend(context.Background(), store.OpenOptions{DBPath: filepath.Join(t.TempDir(), "s.db"), Mode: store.RW})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	return st
}

// freshParity keeps one store up to date with dir and returns the check that it
// holds, after a run, what a first index of the same tree holds.
func freshParity(t *testing.T, dir string) func(step string) Result {
	t.Helper()
	ctx := context.Background()
	st := parityStore(t)
	return func(step string) Result {
		t.Helper()
		res, err := IndexDir(ctx, st, dir)
		if err != nil {
			t.Fatal(err)
		}
		fresh := parityStore(t)
		if _, err := IndexDir(ctx, fresh, dir); err != nil {
			t.Fatal(err)
		}
		got, want := graphOf(t, st), graphOf(t, fresh)
		var diff []string
		for _, l := range want {
			if !slices.Contains(got, l) {
				diff = append(diff, "missing "+l)
			}
		}
		for _, l := range got {
			if !slices.Contains(want, l) {
				diff = append(diff, "extra   "+l)
			}
		}
		if len(diff) > 0 {
			t.Errorf("%s: incremental differs from fresh:\n%s", step, strings.Join(diff[:min(len(diff), 8)], "\n"))
		}
		return res
	}
}

// After any change an incremental run holds what a first index of the same tree
// holds. Each step changes some files and leaves their users alone.
func TestIncrementalRunMatchesAFreshIndex(t *testing.T) {
	dir := t.TempDir()
	write := func(rel, body string) {
		t.Helper()
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// More methods of one name than a name lookup returns (200).
	var many strings.Builder
	many.WriteString("package many\n")
	for i := range 210 {
		fmt.Fprintf(&many, "\ntype T%03d struct{}\n\nfunc (T%03d) Frob() {}\n", i, i)
	}
	write("go.mod", "module example.com/m\n\ngo 1.24\n")
	write("many/many.go", many.String())
	write("iface/iface.go", "package iface\n\ntype Frobber interface {\n\tFrob()\n\tTag()\n}\n")
	write("impl/impl.go", "package impl\n\ntype Real struct{}\n\nfunc (Real) Frob() {}\n\nfunc (Real) Tag() {}\n")
	write("maker/maker.go", "package maker\n\ntype A struct{}\n\nfunc (*A) Spin() {}\n\ntype B struct{}\n\nfunc (*B) Spin() {}\n\nfunc New() *A { return nil }\n\ntype Items []*A\n")
	write("use/use.go", `package use

import (
	"example.com/m/extra"
	"example.com/m/iface"
	"example.com/m/maker"
	"example.com/m/many"
	"example.com/m/newpkg"
)

func Dispatch(f iface.Frobber) { f.Frob() }

func Each(xs maker.Items) {
	for _, x := range xs {
		x.Spin()
	}
}

func Typed(x many.T209) { x.Frob() }

func Built() {
	x := maker.New()
	x.Spin()
}

func Later() {
	extra.Later()
	newpkg.Fresh()
}
`)
	write("extra/extra.go", "package extra\n\nfunc Early() {}\n")
	write("extra/gone.go", "package extra\n\nfunc Gone() { Early() }\n")
	// Package variables: called in their own package and in another one, and one
	// that is another package's variable or constructed value in turn.
	write("vars/vars.go", "package vars\n\nimport \"example.com/m/maker\"\n\nvar Direct maker.A\n\nvar Built = maker.New()\n\nvar hidden maker.A\n\nvar Alias = hidden\n")
	write("vars/own.go", "package vars\n\nfunc Own() {\n\tDirect.Spin()\n\tBuilt.Spin()\n\tAlias.Spin()\n\tLate.Spin()\n}\n")
	write("chain/chain.go", "package chain\n\nimport \"example.com/m/vars\"\n\nvar Far = vars.Built\n")
	write("outer/outer.go", `package outer

import (
	"example.com/m/chain"
	"example.com/m/vars"
)

func Outer() {
	vars.Direct.Spin()
	vars.Alias.Spin()
	vars.Late.Spin()
}

func Far() { chain.Far.Spin() }
`)

	check := freshParity(t, dir)
	check("first run")
	probe := newParityStore(t)
	index(t, probe, dir)
	for _, src := range []string{"vars/own.go::Own", "outer/outer.go::Outer", "outer/outer.go::Far"} {
		if len(targetsFrom(t, probe, src, "calls")) == 0 {
			t.Fatalf("%s calls nothing: the variable steps exercise nothing", src)
		}
	}

	steps := []struct {
		name  string
		apply func()
	}{
		{"caller touched", func() {
			b, err := os.ReadFile(filepath.Join(dir, "use/use.go"))
			if err != nil {
				t.Fatal(err)
			}
			write("use/use.go", string(b)+"\nfunc Touched() {}\n")
		}},
		{"called function added", func() { write("extra/extra.go", "package extra\n\nfunc Early() {}\n\nfunc Later() {}\n") }},
		{"imported directory added", func() { write("newpkg/n.go", "package newpkg\n\nfunc Fresh() {}\n") }},
		{"constructor result changed", func() {
			write("maker/maker.go", "package maker\n\ntype A struct{}\n\nfunc (*A) Spin() {}\n\ntype B struct{}\n\nfunc (*B) Spin() {}\n\nfunc New() *B { return nil }\n\ntype Items []*B\n")
		}},
		{"implementer added", func() {
			write("impl/other.go", "package impl\n\ntype Other struct{}\n\nfunc (Other) Frob() {}\n\nfunc (Other) Tag() {}\n")
		}},
		{"method removed", func() { write("impl/impl.go", "package impl\n\ntype Real struct{}\n\nfunc (Real) Frob() {}\n") }},
		{"interface grew", func() {
			write("iface/iface.go", "package iface\n\ntype Frobber interface {\n\tFrob()\n\tTag()\n\tMore()\n}\n")
		}},
		{"variable type changed", func() {
			write("vars/vars.go", "package vars\n\nimport \"example.com/m/maker\"\n\nvar Direct maker.B\n\nvar Built = maker.New()\n\nvar hidden maker.A\n\nvar Alias = hidden\n")
		}},
		{"unexported variable behind an exported one changed", func() {
			write("vars/vars.go", "package vars\n\nimport \"example.com/m/maker\"\n\nvar Direct maker.B\n\nvar Built = maker.New()\n\nvar hidden maker.B\n\nvar Alias = hidden\n")
		}},
		{"constructor of a variable changed", func() {
			write("maker/maker.go", "package maker\n\ntype A struct{}\n\nfunc (*A) Spin() {}\n\ntype B struct{}\n\nfunc (*B) Spin() {}\n\nfunc New() *A { return nil }\n\ntype Items []*B\n")
		}},
		{"variable added", func() { write("vars/late.go", "package vars\n\nimport \"example.com/m/maker\"\n\nvar Late maker.A\n") }},
		{"variable of a second build", func() {
			write("vars/late_windows.go", "package vars\n\nimport \"example.com/m/maker\"\n\nvar Late maker.B\n")
		}},
		{"second build removed", func() {
			if err := os.Remove(filepath.Join(dir, "vars/late_windows.go")); err != nil {
				t.Fatal(err)
			}
		}},
		{"variable removed", func() {
			if err := os.Remove(filepath.Join(dir, "vars/late.go")); err != nil {
				t.Fatal(err)
			}
		}},
		{"file deleted", func() {
			if err := os.Remove(filepath.Join(dir, "extra/gone.go")); err != nil {
				t.Fatal(err)
			}
		}},
		{"directory deleted", func() {
			if err := os.RemoveAll(filepath.Join(dir, "newpkg")); err != nil {
				t.Fatal(err)
			}
		}},
	}
	for _, s := range steps {
		s.apply()
		check(s.name)
	}
}

// The same for TypeScript: an edge depends on the modules an import leads to
// and on the files that configure where it leads.
func TestIncrementalScriptRunMatchesAFreshIndex(t *testing.T) {
	dir := t.TempDir()
	put := func(files map[string]string) func() {
		return func() { putFiles(t, dir, files) }
	}
	remove := func(rel string) func() {
		return func() {
			if err := os.Remove(filepath.Join(dir, rel)); err != nil {
				t.Fatal(err)
			}
		}
	}
	put(map[string]string{
		"lib/a.ts":                  "export function brew() {}\nexport class Base { pour() {} }\n",
		"lib/b.ts":                  "export function brew() {}\n",
		"lib/a/index.ts":            "export function brew() {}\nexport class Base { pour() {} }\n",
		"barrel/index.ts":           "export * from '../lib/a'\n",
		"web/one.ts":                "import { brew } from '../barrel'\nexport function one() { brew() }\n",
		"web/two.ts":                "import { brew } from '@/brew'\nexport function two() { brew() }\n",
		"web/three.ts":              "import { later } from '../later/mod'\nexport function three() { later() }\n",
		"web/four.ts":               "import { brew } from '@cafe/pot'\nexport function four() { brew() }\n",
		"web/five.ts":               "import { Base } from '../lib/a'\nexport class Cup extends Base { fill() { this.pour(); this.steep() } }\n",
		"web/tsconfig.json":         `{"extends": "../base.json"}`,
		"base.json":                 `{"compilerOptions": {"paths": {"@/*": ["./lib/a/*"], "@/brew": ["./lib/a.ts"]}}}`,
		"pkg/pot/package.json":      `{"name": "@cafe/pot", "main": "one.ts"}`,
		"pkg/pot/one.ts":            "export function brew() {}\n",
		"pkg/pot/two.ts":            "export function brew() {}\n",
		"main/untouched/keep.ts":    "export const keep = 1\n",
		"main/untouched/go/main.go": "package main\n\nfunc main() { helper() }\n\nfunc helper() {}\n",
	})()
	check := freshParity(t, dir)
	check("first run")
	steps := []struct {
		name  string
		apply func()
	}{
		{"barrel points elsewhere", put(map[string]string{"barrel/index.ts": "export * from '../lib/b'\n"})},
		{"tsconfig paths", put(map[string]string{"base.json": `{"compilerOptions": {"paths": {"@/brew": ["./lib/b.ts"]}}}`})},
		{"missing module added", put(map[string]string{"later/mod.ts": "export function later() {}\n"})},
		{"package entry", put(map[string]string{"pkg/pot/package.json": `{"name": "@cafe/pot", "main": "two.ts"}`})},
		{"base class grew", put(map[string]string{"lib/a.ts": "export function brew() {}\nexport class Base { pour() {} steep() {} }\n"})},
		{"export renamed", put(map[string]string{"lib/b.ts": "export function boil() {}\n"})},
		{"export back", put(map[string]string{"lib/b.ts": "export function brew() {}\n"})},
		{"tsconfig added nearer", put(map[string]string{"web/jsconfig.json": `{"compilerOptions": {"paths": {"@/brew": ["../pkg/pot/two.ts"]}}}`, "web/tsconfig.json": `{}`})},
		{"file deleted, index file takes over", remove("lib/a.ts")},
	}
	for _, s := range steps {
		s.apply()
		check(s.name)
	}
}

// A method that goes, comes or moves links the callers of its name through an
// interface again only where that can change a link.
func TestAMethodChangeRelinksOnlyCallsItCanChange(t *testing.T) {
	dir := t.TempDir()
	write := func(files map[string]string) { putFiles(t, dir, files) }
	remove := func(rel string) {
		t.Helper()
		if err := os.Remove(filepath.Join(dir, rel)); err != nil {
			t.Fatal(err)
		}
	}
	write(map[string]string{
		"go.mod":     "module example.com/m\n\ngo 1.24\n",
		"shape/s.go": "package shape\n\ntype Namer interface {\n\tLabel() string\n}\n\ntype Pinger interface {\n\tPing()\n}\n",
		"impl/a.go":  "package impl\n\ntype A struct{}\n\nfunc (A) Label() string { return \"\" }\n",
		"impl/b.go":  "package impl\n\nfunc (A) Extra() {}\n\nfunc Helper() {}\n",
		"use/use.go": "package use\n\nimport (\n\t\"example.com/m/impl\"\n\t\"example.com/m/shape\"\n)\n\n" +
			"func Call(n shape.Namer) { n.Label() }\n\nfunc Typed(a impl.A) { a.Label() }\n\nfunc Help() { impl.Helper() }\n",
		// S shadows the Run2 it embeds, and N has no method yet.
		"emb/t.go":      "package emb\n\ntype T struct{}\n\nfunc (T) Run2() {}\n\ntype S struct{ T }\n",
		"emb/own.go":    "package emb\n\nfunc (S) Run2() {}\n",
		"embuse/u.go":   "package embuse\n\nimport \"example.com/m/emb\"\n\nfunc F(s emb.S) { s.Run2() }\n",
		"named/n.go":    "package named\n\ntype N int\n",
		"nameduse/u.go": "package nameduse\n\nimport \"example.com/m/named\"\n\nfunc G() {\n\tx := named.N(1)\n\tx.Mark()\n}\n",
		"ping/use.go":   "package ping\n\nimport \"example.com/m/shape\"\n\nfunc Call(p shape.Pinger) { p.Ping() }\n",
	})
	// One more implementer than a call links to.
	for i := range maxDispatchCandidates + 1 {
		write(map[string]string{fmt.Sprintf("many/t%d.go", i): fmt.Sprintf("package many\n\ntype T%d struct{}\n\nfunc (T%d) Ping() {}\n", i, i)})
	}
	check := freshParity(t, dir)
	check("first run")

	// A still has all Namer needs and its Label, and the links to Helper go with
	// it, so no call elsewhere can change.
	remove("impl/b.go")
	if got := check("unrelated method and function deleted").Relinked; got != 1 {
		t.Errorf("directories linked again = %d, want 1: impl, which lost the file", got)
	}
	// Under the cap now, so the call links to all that are left.
	remove("many/t0.go")
	if got := check("implementer over the cap deleted").Relinked; got != 2 {
		t.Errorf("directories linked again = %d, want 2: many and the caller of Ping", got)
	}
	remove("impl/a.go")
	write(map[string]string{"impl/c.go": "package impl\n\ntype A struct{}\n\nfunc (A) Label() string { return \"\" }\n"})
	check("method moved to another file")
	remove("impl/c.go")
	check("implementer deleted")
	remove("emb/own.go")
	check("shadowing method deleted")
	write(map[string]string{"named/m.go": "package named\n\nfunc (N) Mark() {}\n"})
	check("first method of a type added")
}
