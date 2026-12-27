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

// After any change an incremental run holds what a first index of the same tree
// holds. Each step changes some files and leaves their users alone.
func TestIncrementalRunMatchesAFreshIndex(t *testing.T) {
	ctx := context.Background()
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

	st := parityStore(t)
	check := func(step string) {
		t.Helper()
		if _, err := IndexDir(ctx, st, dir); err != nil {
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
	}
	check("first run")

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
