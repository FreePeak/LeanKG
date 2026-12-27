package index

import (
	"slices"
	"testing"
)

// pkgVarTree declares package-level variables in every form the syntax types
// and one function per use, so that each call names its own case.
var pkgVarTree = map[string]string{
	"go.mod": "module " + modPath + "\n\ngo 1.24\n",
	"lib/lib.go": `package lib

type Inner struct{}

func (*Inner) Deep() {}

type T struct{ Inner *Inner }

func (*T) Run() {}

func New() *T { return nil }

func Pair() (int, *Inner) { return 0, nil }

var Default = New()
var Std T
var std = &T{}
var Shared = std
var List = []*Inner{}
`,
	"app/types.go": `package app

import "example.com/m/lib"

type S struct{ field *lib.Inner }

func (S) Local() {}

type O struct{}

func (O) Local() {}

type Base struct{}

func (Base) Promoted() {}

type Wrap struct{ Base }

type Box[E any] struct{}

func (*Box[E]) Put(E) {}

func NewBox[E any]() *Box[E] { return nil }

type Doer interface{ Perform() }

type impl struct{}

func (*impl) Perform() {}

func NewS() *S { return nil }

func two() (*S, *Wrap) { return nil, nil }
`,
	"app/vars.go": `package app

import "example.com/m/lib"

var plain S
var ptr *S
var lit = S{}
var addr = &S{}
var neu = new(S)
var made = NewS()
var first, second = two()

var (
	grouped  S
	grouped2 = &Wrap{}
)

var foreign lib.T
var foreignMade = lib.New()
var count, inner = lib.Pair()
var embed Wrap
var box Box[int]
var boxed = NewBox[int]()
var iface Doer = &impl{}
var copied = plain
var many []*S
var unknown = func() *S { return nil }()
`,
	"app/use.go": `package app

import "example.com/m/lib"

func usePlain()     { plain.Local() }
func usePtr()       { ptr.Local() }
func useLit()       { lit.Local() }
func useAddr()      { addr.Local() }
func useNew()       { neu.Local() }
func useCtor()      { made.Local() }
func useMulti1()    { first.Local() }
func useMulti2()    { second.Promoted() }
func useGrouped()   { grouped.Local() }
func useGrouped2()  { grouped2.Promoted() }
func useForeign()   { foreign.Run() }
func useForeignC()  { foreignMade.Run() }
func useForeignP()  { inner.Deep() }
func useEmbed()     { embed.Promoted() }
func useGeneric()   { box.Put(1) }
func useGenericC()  { boxed.Put(1) }
func useCopied()    { copied.Local() }
func useAssigned()  { v := plain; v.Local() }
func useField()     { addr.field.Deep() }
func useChain()     { foreignMade.Inner.Deep() }
func useElem()      { many[0].Local() }
func useRange()     { for _, x := range many { x.Local() } }
func useExpr()      { S.Local(plain) }
func useEmbedName() { embed.Base.Promoted() }
func useEmbedParam(w Wrap) { w.Base.Promoted() }

func useImported()      { lib.Default.Run() }
func useImportedTyped() { lib.Std.Run() }
func useImportedAlias() { lib.Shared.Run() }
func useImportedChain() { lib.Default.Inner.Deep() }
func useImportedElem()  { lib.List[0].Deep() }

func shadowParam(plain O) { plain.Local() }
func shadowLocal()        { plain := O{}; plain.Local() }
func shadowDecl()         { var plain O; plain.Local() }
func shadowUnknown()      { plain := unknown; plain.Local() }
func shadowResult() (plain O) {
	plain.Local()
	return
}
func shadowEnded() {
	{
		plain := O{}
		_ = plain
	}
	plain.Local()
}

func useUnknown() { unknown.Local() }
`,
}

func TestGoPackageVariableReceivers(t *testing.T) {
	const (
		local    = "app/types.go::S.Local"
		other    = "app/types.go::O.Local"
		promoted = "app/types.go::Base.Promoted"
		put      = "app/types.go::Box.Put"
		run      = "lib/lib.go::T.Run"
		deep     = "lib/lib.go::Inner.Deep"
	)
	st, dir := newCrossTree(t)
	putFiles(t, dir, pkgVarTree)
	indexTree(t, st, dir)

	for fn, want := range map[string]string{
		"usePlain": local, "usePtr": local, "useLit": local, "useAddr": local,
		"useNew": local, "useCtor": local, "useMulti1": local, "useMulti2": promoted,
		"useGrouped": local, "useGrouped2": promoted, "useForeign": run,
		"useForeignC": run, "useForeignP": deep, "useEmbed": promoted,
		"useGeneric": put, "useGenericC": put, "useCopied": local,
		"useAssigned": local, "useField": deep, "useChain": deep,
		"useElem": local, "useRange": local, "useExpr": local,
		"useImported": run, "useImportedTyped": run, "useImportedAlias": run,
		"useImportedChain": deep, "useImportedElem": deep,
		"useEmbedName": promoted, "useEmbedParam": promoted,
		"shadowParam": other, "shadowLocal": other, "shadowDecl": other,
		"shadowResult": other, "shadowEnded": local,
		"shadowUnknown": "", "useUnknown": "",
	} {
		got := targetsFrom(t, st, "app/use.go::"+fn, "calls")
		if want == "" {
			if len(got) != 0 {
				t.Errorf("%s: calls %v, want none", fn, got)
			}
		} else if !slices.Equal(got, []string{want}) {
			t.Errorf("%s: calls %v, want [%s]", fn, got, want)
		}
	}
}

// TestGoInterfaceVariableStaysDispatch: a variable of an interface type calls
// through the interface, whatever it is initialised with.
func TestGoInterfaceVariableStaysDispatch(t *testing.T) {
	st, dir := newCrossTree(t)
	putFiles(t, dir, pkgVarTree)
	putFiles(t, dir, map[string]string{"app/iface.go": "package app\n\nfunc useIface() { iface.Perform() }\n"})
	indexTree(t, st, dir)

	for target, want := range map[string]string{
		"app/types.go::Doer.Perform": "interface-spec",
		"app/types.go::impl.Perform": "interface-dispatch",
	} {
		r, ok := edgeTo(t, st, "app/iface.go::useIface", target, "calls")
		if !ok {
			t.Fatalf("no calls edge to %s; outgoing %v", target, targetsFrom(t, st, "app/iface.go::useIface", "calls"))
		}
		if got, _ := r.Metadata["resolution"].(string); got != want || r.Confidence != dispatchConf {
			t.Errorf("%s: resolution %q at %v, want %q at %v", target, got, r.Confidence, want, dispatchConf)
		}
	}
}

// TestGoPackageVariableOfTwoBuildsIsNotGuessed: variables that platform files
// declare with different types type nothing for a caller both builds take.
func TestGoPackageVariableOfTwoBuildsIsNotGuessed(t *testing.T) {
	const local, other = "app/types.go::S.Local", "app/types.go::O.Local"
	st, dir := newCrossTree(t)
	putFiles(t, dir, pkgVarTree)
	putFiles(t, dir, map[string]string{
		"app/v_linux.go":   "package app\n\nvar variant S\nvar same S\nvar picked = pick()\n\nfunc pick() *S { return nil }\n\ntype held struct{ in S }\n\nvar holder held\n\nfunc onLinux() { variant.Local() }\n",
		"app/v_windows.go": "package app\n\nvar variant O\nvar same S\nvar picked = pick()\n\nfunc pick() *O { return nil }\n\ntype held struct{ in O }\n\nvar holder held\n",
		"app/anywhere.go":  "package app\n\nfunc useVariant() { variant.Local() }\nfunc useSame() { same.Local() }\nfunc usePicked() { picked.Local() }\nfunc useHeld() { holder.in.Local() }\nfunc useLocal() { v := pick(); v.Local() }\n",
	})
	indexTree(t, st, dir)

	for src, want := range map[string][]string{
		"app/v_linux.go::onLinux":     {local},
		"app/anywhere.go::useVariant": nil,
		"app/anywhere.go::useSame":    {local},
		"app/anywhere.go::usePicked":  nil,
		"app/anywhere.go::useHeld":    nil,
		// A local keeps what it had: only a package variable refuses to choose.
		"app/anywhere.go::useLocal": {other, "app/v_linux.go::pick", "app/v_windows.go::pick"},
	} {
		if got := targetsFrom(t, st, src, "calls"); !slices.Equal(got, want) {
			t.Errorf("%s: calls %v, want %v (not %s)", src, got, want, other)
		}
	}
}

// TestGoPackageVariableOfTestFiles: a variable a test file declares types the
// calls of test files alone, and an external test package reads its own.
func TestGoPackageVariableOfTestFiles(t *testing.T) {
	const local, other, run = "app/types.go::S.Local", "app/types.go::O.Local", "lib/lib.go::T.Run"
	st, dir := newCrossTree(t)
	putFiles(t, dir, pkgVarTree)
	putFiles(t, dir, map[string]string{
		"app/vars_test.go":   "package app\n\nvar fixture S\n",
		"app/use_test.go":    "package app\n\nfunc helpFixture() { fixture.Local() }\nfunc helpPlain() { plain.Local() }\n",
		"app/nontest.go":     "package app\n\nfunc useFixture() { fixture.Local() }\n",
		"lib/export_test.go": "package lib\n\nvar Hidden = std\n",
		"lib/x_test.go":      "package lib_test\n\nimport \"example.com/m/lib\"\n\nvar own lib.T\n\nfunc helpHidden() { lib.Hidden.Run() }\nfunc helpOwn() { own.Run() }\n",
		"other/o_test.go":    "package other\n\nimport \"example.com/m/lib\"\n\nfunc helpForeignHidden() { lib.Hidden.Run() }\n",
		"other/o.go":         "package other\n",
	})
	indexTree(t, st, dir)

	for src, want := range map[string][]string{
		"app/use_test.go::helpFixture":       {local},
		"app/use_test.go::helpPlain":         {local},
		"app/nontest.go::useFixture":         nil,
		"lib/x_test.go::helpHidden":          {run},
		"lib/x_test.go::helpOwn":             {run},
		"other/o_test.go::helpForeignHidden": nil,
	} {
		if got := targetsFrom(t, st, src, "calls"); !slices.Equal(got, want) {
			t.Errorf("%s: calls %v, want %v (not %s)", src, got, want, other)
		}
	}
}

// TestGoPackageVariableStaysInItsPackageClause: a folder of independent
// programs gives each its own variables and methods.
func TestGoPackageVariableStaysInItsPackageClause(t *testing.T) {
	st, dir := newCrossTree(t)
	program := func(name, rest string) string {
		return "package " + name + "\n\ntype S struct{}\n\nfunc (S) Local() {}\n\n" + rest
	}
	putFiles(t, dir, map[string]string{
		"go.mod":        "module " + modPath + "\n\ngo 1.24\n",
		"prog/one.go":   program("one", "var shared S\n"),
		"prog/two.go":   program("two", "func use() { shared.Local() }\n"),
		"prog/three.go": program("three", "var mine S\n\nfunc use() { mine.Local() }\n"),
		// A method expression reads no variable: it links as it did, here
		// through the dot import of a package in the same folder.
		"dot/lib.go":  "package lib\n\ntype T struct{}\n\nfunc (T) Sum() {}\n",
		"dot/main.go": "package main\n\nimport . \"./lib\"\n\nfunc use(v T) { T.Sum(v) }\n",
	})
	indexTree(t, st, dir)

	for src, want := range map[string][]string{
		"prog/two.go::use":   nil,
		"dot/main.go::use":   {"dot/lib.go::T.Sum"},
		"prog/three.go::use": {"prog/three.go::S.Local"},
	} {
		if got := targetsFrom(t, st, src, "calls"); !slices.Equal(got, want) {
			t.Errorf("%s: calls %v, want %v", src, got, want)
		}
	}
}

// TestGoFieldHidesPromotedMethod: a field named like a method of an embedded
// type is what x.Name reads.
func TestGoFieldHidesPromotedMethod(t *testing.T) {
	st, dir := newCrossTree(t)
	putFiles(t, dir, pkgVarTree)
	putFiles(t, dir, map[string]string{
		"app/hide.go": "package app\n\ntype Hiding struct {\n\tWrap\n\tPromoted S\n}\n\nvar hiding Hiding\n\n" +
			"func keep(S) {}\n\nfunc useHidden() { keep(hiding.Promoted) }\n",
	})
	indexTree(t, st, dir)

	if got := targetsFrom(t, st, "app/hide.go::useHidden", "references"); slices.Contains(got, "app/types.go::Base.Promoted") {
		t.Errorf("useHidden reads the field, yet references %v", got)
	}
}
