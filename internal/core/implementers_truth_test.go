package core_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/FreePeak/LeanKG/internal/core"
)

func implementersOf(t *testing.T, e *core.Engine, symbol string) string {
	t.Helper()
	return compactText(t, e, core.QueryRequest{Action: "implementers", Query: symbol, Limit: 1000})
}

// wantImplementers checks the listed types, a "?" for a doubtful one, and the
// state words.
func wantImplementers(t *testing.T, e *core.Engine, symbol, names, state string) {
	t.Helper()
	text := implementersOf(t, e, symbol)
	var got []string
	for _, line := range strings.Split(text, "\n") {
		f := strings.Fields(line)
		if len(f) > 3 && f[2] == "implements" {
			name := f[1]
			if strings.HasPrefix(f[4], "?") {
				name += "?"
			}
			got = append(got, name)
		}
	}
	want := strings.Fields(names)
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("%s lists %q, want %q\n%s", symbol, strings.Join(got, " "), names, text)
	}
	if !strings.Contains(text, state) {
		t.Errorf("%s lacks %q\n%s", symbol, state, text)
	}
}

// A name that more elements hold than one lookup returns is read whole.
func TestImplementersOfACommonNameAreAll(t *testing.T) {
	var b strings.Builder
	b.WriteString("package b\n")
	for i := range 250 {
		fmt.Fprintf(&b, "\ntype T%03d struct{}\n\nfunc (T%03d) String() string { return \"\" }\n", i, i)
	}
	e := indexed(t, map[string]string{
		"go.mod": "module ex\n\ngo 1.24\n",
		"a/a.go": "package a\n\ntype Stringer interface {\n\tString() string\n}\n",
		"b/b.go": b.String(),
	})
	text := implementersOf(t, e, "a/a.go::Stringer")
	if !strings.Contains(text, "-- implementers of a/a.go::Stringer: 250, complete;") {
		t.Errorf("want 250, complete:\n%s", text[max(0, len(text)-300):])
	}
}

// An alias and a definition from another interface are followed; every type
// implements any.
func TestImplementersFollowAliasesAndDefinitions(t *testing.T) {
	e := indexed(t, map[string]string{
		"go.mod":  "module ex\n\ngo 1.24\n",
		"fs/f.go": "package fs\n\ntype FileInfo interface {\n\tName() string\n}\n",
		"os/o.go": "package os\n\nimport \"ex/fs\"\n\ntype FileInfo = fs.FileInfo\n\ntype Named fs.FileInfo\n\n" +
			"type Value any\n\ntype Token = interface{}\n\ntype file struct{}\n\nfunc (file) Name() string { return \"\" }\n",
	})
	for _, symbol := range []string{"os/o.go::FileInfo", "os/o.go::Named"} {
		wantImplementers(t, e, symbol, "file", ": 1, complete;")
	}
	for _, symbol := range []string{"os/o.go::Value", "os/o.go::Token"} {
		text := implementersOf(t, e, symbol)
		if !strings.Contains(text, "every type implements it") || strings.Contains(text, ": 0, ") || strings.Contains(text, "nothing implements") {
			t.Errorf("%s:\n%s", symbol, text)
		}
	}
}

// An interface written on one line, or in a group, has its methods.
func TestImplementersOfAOneLineAndAGroupedInterface(t *testing.T) {
	e := indexed(t, map[string]string{
		"go.mod": "module ex\n\ngo 1.24\n",
		"a/a.go": "package a\n\ntype One interface{ Read() }\n\ntype (\n\t// Two reads and closes.\n\tTwo interface {\n\t\tRead()\n\t\tClose()\n\t}\n)\n",
		"b/b.go": "package b\n\ntype R struct{}\n\nfunc (R) Read() {}\n\ntype RC struct{}\n\nfunc (RC) Read()  {}\nfunc (RC) Close() {}\n",
	})
	wantImplementers(t, e, "a/a.go::One", "R RC", ": 2, complete;")
	wantImplementers(t, e, "a/a.go::Two", "RC", ": 1, complete;")
	wantImplementers(t, e, "a/a.go::One.Read", "R.Read RC.Read", ": 2, complete;")
}

// The whole method set is compared, embedded interfaces included, with the
// parameter and result types wherever they are written.
func TestImplementersCompareSignatures(t *testing.T) {
	e := indexed(t, map[string]string{
		"go.mod": "module ex\n\ngo 1.24\n",
		"a/a.go": "package a\n\ntype Token struct{}\n\ntype ID = Token\n\ntype Value interface {\n\tString() string\n\tSet(string) error\n}\n\n" +
			"type Reader interface {\n\tRead(p []byte, t *Token) (int, error)\n}\n\ntype Extra interface {\n\tValue\n\tExtra()\n}\n",
		"b/b.go": "package b\n\nimport x \"ex/a\"\n\n" +
			// Set takes another type.
			"type Float struct{}\n\nfunc (*Float) String() string   { return \"\" }\nfunc (*Float) Set(float64)      {}\n\n" +
			"type Str struct{}\n\nfunc (*Str) String() string      { return \"\" }\nfunc (*Str) Set(s string) error { return nil }\n\n" +
			"type Ptr struct{}\n\nfunc (Ptr) Read(b []uint8, t *x.ID) (n int, err error) { return }\n\n" +
			"type Other struct{}\n\nfunc (Other) Read(b []byte, t x.Token) (int, error) { return 0, nil }\n\n" +
			// Str gives String and Set, Extra its own.
			"type All struct {\n\t*Str\n}\n\nfunc (All) Extra() {}\n\ntype Only struct{}\n\nfunc (Only) Extra() {}\n\n" +
			"type Box[T any] struct{}\n\nfunc (Box[T]) String() string { return \"\" }\nfunc (Box[T]) Set(v T) error  { return nil }\n",
	})
	wantImplementers(t, e, "a/a.go::Value", "All Box? Str", "not verified")
	wantImplementers(t, e, "a/a.go::Reader", "Ptr", ": 1, complete;")
	wantImplementers(t, e, "a/a.go::Extra", "All", ": 1, complete;")
}

// Methods reach a type through embedded structs and interfaces; two embedded
// types that give one method at one depth give it to no method set.
func TestImplementersThroughEmbedding(t *testing.T) {
	e := indexed(t, map[string]string{
		"go.mod": "module ex\n\ngo 1.24\n",
		"a/a.go": "package a\n\ntype R interface {\n\tRead()\n}\n\ntype RC interface {\n\tR\n\tClose()\n}\n",
		"b/b.go": "package b\n\nimport \"ex/a\"\n\ntype Wrap struct{ a.RC }\n\ntype Deep struct{ *Wrap }\n\n" +
			"type Base struct{}\n\nfunc (Base) Read() {}\n\ntype Other struct{}\n\nfunc (Other) Read() {}\n\n" +
			"type Both struct {\n\tBase\n\tOther\n}\n\nfunc (Both) Close() {}\n",
		// A test file adds nothing to a type the build sees.
		"b/b_test.go": "package b\n\ntype Fake struct{}\n\nfunc (Fake) Read()  {}\nfunc (Fake) Close() {}\n\nfunc (Base) Close() {}\n",
	})
	wantImplementers(t, e, "a/a.go::RC", "Deep Wrap Fake", ": 3 (1 in tests), complete;")
}

// What the index does not hold cannot be checked, and the answer says so.
func TestImplementersSayWhatIsNotChecked(t *testing.T) {
	e := indexed(t, map[string]string{
		"go.mod": "module ex\n\ngo 1.24\n",
		"a/a.go": "package a\n\nimport \"io\"\n\ntype RC interface {\n\tio.Reader\n\tClose() error\n}\n\ntype Closer interface {\n\tClose() error\n}\n",
		"b/b.go": "package b\n\nimport \"example.com/bytes\"\n\ntype W struct{}\n\nfunc (W) Close() error { return nil }\n\ntype Buf struct{ *bytes.Buffer }\n",
	})
	wantImplementers(t, e, "a/a.go::RC", "W?", "not verified")
	text := implementersOf(t, e, "a/a.go::Closer")
	if !strings.Contains(text, "not checked, as a type they embed is not indexed: b::Buf") || !strings.Contains(text, ": 1, not verified;") {
		t.Errorf("a type from outside may hold the method:\n%s", text)
	}
	out, err := e.Query(context.Background(), core.QueryRequest{Action: "callers", Query: "a/a.go::RC"})
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(out["implementers"], out["implementers_uncertain"]); got != "[b/b.go::W] [b/b.go::W]" {
		t.Errorf("json: %s", got)
	}
}

// A method on an alias is its target's, a type defined from a struct promotes
// what it embeds, and a method of a test file is no method of a built type.
func TestImplementersOfAliasesDefinedTypesAndTestMethods(t *testing.T) {
	e := indexed(t, map[string]string{
		"go.mod": "module ex\n\ngo 1.24\n",
		"a/a.go": "package a\n\ntype S interface {\n\tString() string\n}\n",
		"b/b.go": "package b\n\ntype Token uint\n\ntype token = Token\n\nfunc (token) String() string { return \"\" }\n\n" +
			"type Base struct{}\n\nfunc (Base) String() string { return \"\" }\n\ntype Wrap struct{ Base }\n\ntype Def Wrap\n\ntype Plain Base\n\ntype Nat struct{}\n",
		"b/b_test.go": "package b\n\nfunc (Nat) String() string { return \"\" }\n",
	})
	wantImplementers(t, e, "a/a.go::S", "Base Def Token Wrap", ": 4, complete;")
}

// A struct that embeds the predeclared error has its method.
func TestImplementersThroughAnEmbeddedError(t *testing.T) {
	e := indexed(t, map[string]string{
		"go.mod": "module ex\n\ngo 1.24\n",
		"a/a.go": "package a\n\ntype Timeout interface {\n\terror\n\tTimeout() bool\n}\n",
		"b/b.go": "package b\n\ntype Wrap struct{ error }\n\nfunc (Wrap) Timeout() bool { return true }\n",
	})
	wantImplementers(t, e, "a/a.go::Timeout", "Wrap", ": 1, complete;")
}

// A field hides a promoted method, an alias embeds what it names, and a name a
// signature cannot resolve is not a difference.
func TestImplementersFieldsAliasesAndUnresolvedNames(t *testing.T) {
	e := indexed(t, map[string]string{
		"go.mod": "module ex\n\ngo 1.24\n",
		"a/a.go": "package a\n\ntype Token struct{}\n\ntype S interface {\n\tString() string\n}\n\ntype P interface {\n\tPut(Token)\n}\n",
		"b/b.go": "package b\n\ntype Base struct{}\n\nfunc (Base) String() string { return \"\" }\n\ntype Alias = Base\n\ntype Through struct{ Alias }\n\n" +
			"type Hidden struct {\n\tBase\n\tString string\n}\n",
		"c/c.go": "package c\n\nimport . \"ex/a\"\n\ntype Dot struct{}\n\nfunc (Dot) Put(Token) {}\n",
		"d/d.go": "package d\n\nimport . \"example.com/dep\"\n\ntype Far struct{}\n\nfunc (Far) Put(Token) {}\n",
	})
	wantImplementers(t, e, "a/a.go::S", "Base Through", ": 2, complete;")
	wantImplementers(t, e, "a/a.go::P", "Dot Far?", "not verified")
}

// Aliases of two builds that name each other end somewhere.
func TestImplementersSurviveAliasesThatNameEachOther(t *testing.T) {
	e := indexed(t, map[string]string{
		"go.mod":         "module ex\n\ngo 1.24\n",
		"a/a.go":         "package a\n\ntype S interface {\n\tString() string\n}\n",
		"b/b_linux.go":   "package b\n\ntype A = B\n",
		"b/b_windows.go": "package b\n\ntype B = A\n\ntype W struct{ A }\n\nfunc (A) String() string { return \"\" }\n",
	})
	implementersOf(t, e, "a/a.go::S")
}

// Two builds declare one interface with different methods: the one asked about
// is the one read.
func TestImplementersOfAMethodOfOneBuild(t *testing.T) {
	e := indexed(t, map[string]string{
		"go.mod":         "module ex\n\ngo 1.24\n",
		"a/a_linux.go":   "package a\n\ntype S interface {\n\tOpen()\n}\n",
		"a/a_windows.go": "package a\n\ntype S interface {\n\tClose()\n}\n",
		"b/b.go":         "package b\n\ntype W struct{}\n\nfunc (W) Open()  {}\nfunc (W) Close() {}\n",
	})
	for _, symbol := range []string{"a/a_linux.go::S.Open", "a/a_windows.go::S.Close"} {
		if text := implementersOf(t, e, symbol); !strings.Contains(text, "W.") {
			t.Errorf("%s:\n%s", symbol, text)
		}
	}
}

// Only a type from outside that can give a missing method lowers the state.
func TestImplementersLowerOnlyWhatCanChangeTheRows(t *testing.T) {
	e := indexed(t, map[string]string{
		"go.mod": "module ex\n\ngo 1.24\n",
		"a/a.go": "package a\n\ntype Closer interface {\n\tClose() error\n}\n",
		"b/b.go": "package b\n\nimport (\n\t\"sync\"\n\n\t\"example.com/out\"\n)\n\ntype W struct{}\n\nfunc (W) Close() error { return nil }\n\n" +
			// Neither a lock gives Close, nor a type whose own Close hides another.
			"type Locked struct{ sync.Mutex }\n\ntype Both struct {\n\t*sync.RWMutex\n\tsync.WaitGroup\n}\n\n" +
			"type Own struct{ *out.Thing }\n\nfunc (Own) Close() {}\n\ntype Field struct {\n\t*out.Thing\n\tClose bool\n}\n",
	})
	wantImplementers(t, e, "a/a.go::Closer", "W", ": 1, complete;")
}

// What a type has from outside counts wherever it embeds it from, also when the
// other methods are the project's own.
func TestImplementersSayWhatOutsideEmbeddingMayAdd(t *testing.T) {
	e := indexed(t, map[string]string{
		"go.mod": "module ex\n\ngo 1.24\n",
		"a/a.go": "package a\n\ntype Config struct{}\n\n" +
			"type Locked interface {\n\tLock()\n\tSet(Config)\n}\n\n" +
			"type ReadStop interface {\n\tRead([]byte) (int, error)\n\tStop()\n}\n\n" +
			"type Waiter interface {\n\tWait()\n\tHalt()\n}\n",
		"b/b.go": "package b\n\nimport (\n\t\"io\"\n\t\"sync\"\n\n\t\"example.com/go-thing\"\n\t\"ex/a\"\n)\n\n" +
			// Its package is not called as its directory is.
			"type Odd struct{ *thing.Conn }\n\n" +
			"type Store struct{ sync.Mutex }\n\nfunc (Store) Set(a.Config) {}\n\n" +
			"type Stream interface {\n\tio.Reader\n\tOther()\n}\n\ntype Deep struct{ Stream }\n\nfunc (Deep) Stop() {}\n\n" +
			"type Group = sync.WaitGroup\n\ntype Under struct{ *Group }\n\ntype Top struct{ Under }\n\nfunc (Top) Halt() {}\n",
	})
	for symbol, gap := range map[string]string{
		"a/a.go::Locked":   "b::Store (sync.Mutex)",
		"a/a.go::ReadStop": "b::Deep (io.Reader)",
		"a/a.go::Waiter":   "b::Odd (thing.Conn), b::Top (sync.WaitGroup)",
	} {
		text := implementersOf(t, e, symbol)
		if !strings.Contains(text, "not verified") || !strings.Contains(text, "not checked, as a type they embed is not indexed: "+gap) {
			t.Errorf("%s: want the gap %s:\n%s", symbol, gap, text)
		}
	}
}

// Two builds declare one struct over different types: neither hides the other's
// method.
func TestImplementersOfAStructOfTwoBuilds(t *testing.T) {
	e := indexed(t, map[string]string{
		"go.mod":         "module ex\n\ngo 1.24\n",
		"a/a.go":         "package a\n\ntype Order interface {\n\tName() string\n}\n\ntype big struct{}\n\nfunc (big) Name() string { return \"\" }\n\ntype little struct{}\n\nfunc (little) Name() string { return \"\" }\n\ntype Twice struct {\n\tbig\n\tlittle\n}\n",
		"a/a_linux.go":   "package a\n\ntype native struct{ little }\n",
		"a/a_windows.go": "package a\n\ntype native struct{ big }\n",
	})
	wantImplementers(t, e, "a/a.go::Order", "big little native", ": 3, complete;")
}

// A signature that only names what an outside type can name too does not rule
// that type out: a local alias of a type that is not the project's, and a name
// a dot import brings in.
func TestImplementersKeepOutsideTypesBehindAliasesAndDotImports(t *testing.T) {
	e := indexed(t, map[string]string{
		"go.mod": "module ex\n\ngo 1.24\n",
		"a/a.go": "package a\n\nimport \"example.com/dep\"\n\ntype ID = string\n\ntype Labels = map[string]ID\n\n" +
			"type Ref = *dep.Thing\n\ntype Identified interface{ ID() ID }\n\ntype Labelled interface{ Labels() Labels }\n\n" +
			"type Reffer interface{ Ref() Ref }\n\ntype Own struct{}\n\ntype Local interface{ Own() []Own }\n",
		"a/dot.go": "package a\n\nimport . \"example.com/dep\"\n\ntype Owned interface{ Owner() Thing }\n",
		"b/b.go":   "package b\n\nimport \"example.com/dep\"\n\ntype Pod struct{ dep.Meta }\n",
	})
	for _, iface := range []string{"a/a.go::Identified", "a/a.go::Labelled", "a/a.go::Reffer", "a/dot.go::Owned"} {
		text := implementersOf(t, e, iface)
		if !strings.Contains(text, "a type they embed is not indexed: b::Pod") || !strings.Contains(text, "not verified") {
			t.Errorf("%s: a type from outside may give the method:\n%s", iface, text)
		}
	}
	// No outside type names a type of the project.
	wantImplementers(t, e, "a/a.go::Local", "", ": 0, complete;")
}

// A package of the project may be called otherwise than its import path ends.
func TestImplementersThroughAPackageNamedOtherwiseThanItsPath(t *testing.T) {
	e := indexed(t, map[string]string{
		"go.mod": "module example.com/store-go/v3\n\ngo 1.24\n",
		"store.go": "package store\n\ntype Target interface {\n\tFetch()\n}\n\n" +
			"type Tagger interface {\n\tTarget\n\tTag()\n}\n",
		"u/u.go": "package u\n\nimport \"example.com/store-go/v3\"\n\ntype Bad struct{ store.Target }\n\nfunc (Bad) Tag() {}\n",
	})
	wantImplementers(t, e, "store.go::Tagger", "Bad", ": 1, complete;")
}

// The name a file writes before a type is the name an import gives it, or the
// package clause of the project's package: never a guess between two.
func TestImplementersReadTheNamesOfImports(t *testing.T) {
	for _, c := range []struct {
		name, rows, state string
		files             map[string]string
	}{
		{"a path end that is another import's package name", "S", ": 1, complete;", map[string]string{
			"a/util/t.go": "package other\n\ntype T struct{ A int }\n",
			"b/t.go":      "package util\n\ntype T struct{ B int }\n",
			"i/i.go":      "package i\n\nimport (\n\t\"ex/a/util\"\n\t\"ex/b\"\n)\n\nvar _ other.T\n\ntype I interface{ M(util.T) }\n",
			"s/s.go":      "package s\n\nimport (\n\t\"ex/b\"\n)\n\ntype S struct{}\n\nfunc (S) M(util.T) {}\n",
			"go.mod":      "module ex\n\ngo 1.24\n",
		}},
		{"the other type of that name", "", ": 0, complete;", map[string]string{
			"a/util/t.go": "package other\n\ntype T struct{ A int }\n",
			"b/t.go":      "package util\n\ntype T struct{ B int }\n",
			"i/i.go":      "package i\n\nimport (\n\t\"ex/a/util\"\n\t\"ex/b\"\n)\n\nvar _ other.T\n\ntype I interface{ M(util.T) }\n",
			"s/s.go":      "package s\n\nimport (\n\t\"ex/a/util\"\n)\n\ntype Wrong struct{}\n\nfunc (Wrong) M(other.T) {}\n",
			"go.mod":      "module ex\n\ngo 1.24\n",
		}},
		{"an outside path end that is a package name of the project", "S", ": 1, complete;", map[string]string{
			"b/t.go": "package util\n\ntype T struct{ B int }\n",
			"i/i.go": "package i\n\nimport (\n\t\"example.com/dep/util\"\n\t\"ex/b\"\n)\n\nvar _ other.T\n\ntype I interface{ M(util.T) }\n",
			"s/s.go": "package s\n\nimport (\n\t\"ex/b\"\n)\n\ntype S struct{}\n\nfunc (S) M(util.T) {}\n",
			"go.mod": "module ex\n\ngo 1.24\n",
		}},
		{"a version path beside a package of the same end", "S S2", ": 2, complete;", map[string]string{
			"api/meta/t.go":   "package meta\n\ntype T struct{ A int }\n",
			"zz/meta/v1/t.go": "package v1\n\ntype T struct{ B int }\n",
			"i/i.go":          "package i\n\nimport (\n\t\"ex/api/meta\"\n\t\"ex/zz/meta/v1\"\n)\n\ntype I interface{ M(meta.T, v1.T) }\n",
			"s/s.go":          "package s\n\nimport (\n\t\"ex/api/meta\"\n\t\"ex/zz/meta/v1\"\n)\n\ntype S struct{}\n\nfunc (S) M(meta.T, v1.T) {}\n",
			"s2/s.go":         "package s2\n\nimport (\n\t\"ex/api/meta\"\n\tw \"ex/zz/meta/v1\"\n)\n\ntype S2 struct{}\n\nfunc (S2) M(meta.T, w.T) {}\n",
			"go.mod":          "module ex\n\ngo 1.24\n",
		}},
		{"an ignored file of another package", "Base S", ": 2, complete;", map[string]string{
			"p/go-x/a_gen.go": "//go:build ignore\n\npackage other\n",
			"p/go-x/x.go":     "package x\n\ntype T struct{ A int }\n\ntype Base struct{}\n",
			"q/go-other/o.go": "package other\n\ntype T struct{ B int }\n\ntype Base struct{}\n\nfunc (Base) M(T) {}\n",
			"i/i.go":          "package i\n\nimport (\n\t\"ex/p/go-x\"\n\t\"ex/q/go-other\"\n)\n\nvar _ x.T\n\ntype I interface{ M(other.T) }\n",
			"s/s.go":          "package s\n\nimport (\n\t\"ex/q/go-other\"\n)\n\ntype S struct{}\n\nfunc (S) M(other.T) {}\n",
			"go.mod":          "module ex\n\ngo 1.24\n",
		}},
		{"an ignored file of another package, embedding", "Base S", ": 2, complete;", map[string]string{
			"p/go-x/a_gen.go": "//go:build ignore\n\npackage other\n",
			"p/go-x/x.go":     "package x\n\ntype T struct{ A int }\n\ntype Base struct{}\n",
			"q/go-other/o.go": "package other\n\ntype T struct{ B int }\n\ntype Base struct{}\n\nfunc (Base) M(T) {}\n",
			"i/i.go":          "package i\n\nimport (\n\t\"ex/q/go-other\"\n)\n\ntype I interface{ M(other.T) }\n",
			"s/s.go":          "package s\n\nimport (\n\t\"ex/p/go-x\"\n\t\"ex/q/go-other\"\n)\n\nvar _ x.T\n\ntype S struct{ other.Base }\n",
			"go.mod":          "module ex\n\ngo 1.24\n",
		}},
		{"a package that only a build tag builds", "S", ": 1, complete;", map[string]string{
			"p/go-x/x.go": "//go:build sometag\n\npackage x\n\ntype T struct{}\n",
			"i/i.go":      "package i\n\nimport (\n\t\"ex/p/go-x\"\n)\n\ntype I interface{ M(x.T) }\n",
			"s/s.go":      "package s\n\nimport (\n\t\"ex/p/go-x\"\n)\n\ntype S struct{}\n\nfunc (S) M(x.T) {}\n",
			"go.mod":      "module ex\n\ngo 1.24\n",
		}},
		{"a dot-imported package of the project", "T", ": 1, complete;", map[string]string{
			"types/t.go": "package types\n\ntype Foo struct{}\n",
			"i/i.go":     "package i\n\nimport (\n\t. \"ex/types\"\n)\n\ntype I interface{ M(Foo) }\n",
			"s/s.go":     "package s\n\nimport (\n\t\"example.com/dep\"\n\t\"ex/types\"\n)\n\ntype S struct{ dep.Base }\n\ntype T struct{}\n\nfunc (T) M(types.Foo) {}\n",
			"go.mod":     "module ex\n\ngo 1.24\n",
		}},
		{"the parameters of a generic alias", "S?", "not verified", map[string]string{
			"i/i.go": "package i\n\ntype L[X any] = []X\n\ntype X struct{}\n\ntype I interface{ M(L[int]) }\n\ntype S struct{}\n\nfunc (S) M([]int) {}\n",
			"go.mod": "module ex\n\ngo 1.24\n",
		}},
		{"an alias that two builds declare", "S?", "not verified", map[string]string{
			"i/a_windows.go": "package i\n\ntype Obj struct{}\n\ntype H = *Obj\n",
			"i/i.go":         "package i\n\ntype I interface{ M(H) }\n\ntype S struct{}\n\nfunc (S) M(string) {}\n",
			"i/h.go":         "//go:build !windows\n\npackage i\n\ntype H = string\n",
			"go.mod":         "module ex\n\ngo 1.24\n",
		}},
		{"unexported members of unnamed types", "S?", "not verified", map[string]string{
			"i/i.go": "package i\n\ntype I interface{ M(struct{ n int }, interface{ n() }) }\n",
			"s/s.go": "package s\n\ntype S struct{}\n\nfunc (S) M(struct{ n int }, interface{ n() }) {}\n",
			"go.mod": "module ex\n\ngo 1.24\n",
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			wantImplementers(t, indexed(t, c.files), "i/i.go::I", c.rows, c.state)
		})
	}
}

// The name of a package is the one its files give on every system, not on the
// one that reads them, and a name that stays unknown loses no row.
func TestImplementersReadPackagesOfEverySystem(t *testing.T) {
	for _, c := range []struct {
		name, rows, state string
		files             map[string]string
	}{
		{"linux files only", "Base S", ": 2, complete;", map[string]string{
			"sys/sys.go": "//go:build linux\n\npackage sys\n\ntype T struct{}\n\ntype Base struct{}\n\nfunc (Base) M(T) {}\n\ntype R interface{ M(T) }\n",
			"i/i.go":     "//go:build linux\n\npackage i\n\nimport \"ex/sys\"\n\ntype I interface{ M(sys.T) }\n",
			"s/s.go":     "//go:build linux\n\npackage s\n\nimport \"ex/sys\"\n\ntype S struct{}\n\nfunc (S) M(sys.T) {}\n",
			"i/doc.go":   "package i\n",
			"s/doc.go":   "package s\n",
			"go.mod":     "module ex\n\ngo 1.24\n",
		}},
		{"linux files only, the interface embeds", "Base S", ": 2, complete;", map[string]string{
			"sys/sys.go": "//go:build linux\n\npackage sys\n\ntype T struct{}\n\ntype Base struct{}\n\nfunc (Base) M(T) {}\n\ntype R interface{ M(T) }\n",
			"i/i.go":     "//go:build linux\n\npackage i\n\nimport \"ex/sys\"\n\ntype I interface{ sys.R }\n",
			"s/s.go":     "//go:build linux\n\npackage s\n\nimport \"ex/sys\"\n\ntype S struct{}\n\nfunc (S) M(sys.T) {}\n",
			"i/doc.go":   "package i\n",
			"s/doc.go":   "package s\n",
			"go.mod":     "module ex\n\ngo 1.24\n",
		}},
		{"linux files only, the struct embeds", "Base S", ": 2, complete;", map[string]string{
			"sys/sys.go": "//go:build linux\n\npackage sys\n\ntype T struct{}\n\ntype Base struct{}\n\nfunc (Base) M(T) {}\n\ntype R interface{ M(T) }\n",
			"i/i.go":     "//go:build linux\n\npackage i\n\nimport \"ex/sys\"\n\ntype I interface{ M(sys.T) }\n",
			"s/s.go":     "//go:build linux\n\npackage s\n\nimport \"ex/sys\"\n\ntype S struct{ sys.Base }\n",
			"i/doc.go":   "package i\n",
			"s/doc.go":   "package s\n",
			"go.mod":     "module ex\n\ngo 1.24\n",
		}},
		{"a documentation file beside the package", "S", ": 1, complete;", map[string]string{
			"store/doc.go": "package documentation\n",
			"store/s.go":   "package store\n\ntype T struct{}\n\ntype R interface{ M(T) }\n",
			"i/i.go":       "package i\n\nimport \"ex/store\"\n\ntype I interface{ store.R }\n",
			"s/s.go":       "package s\n\nimport \"ex/store\"\n\ntype S struct{}\n\nfunc (S) M(store.T) {}\n",
			"go.mod":       "module ex\n\ngo 1.24\n",
		}},
		{"a name that differs by system", "S", ": 1, complete;", map[string]string{
			"p/x/a_darwin.go": "package util\n\ntype T struct{ A int }\n",
			"p/x/a_linux.go":  "package other\n\ntype T struct{ A int }\n",
			"q/util/u.go":     "//go:build linux\n\npackage util\n\ntype T struct{ B int }\n",
			"i/i.go":          "//go:build linux\n\npackage i\n\nimport (\n\t\"ex/p/x\"\n\t\"ex/q/util\"\n)\n\nvar _ other.T\n\ntype I interface{ M(util.T) }\n",
			"i/doc.go":        "package i\n",
			"s/doc.go":        "package s\n",
			"w/doc.go":        "package w\n",
			"s/s.go":          "//go:build linux\n\npackage s\n\nimport w \"ex/q/util\"\n\ntype S struct{}\n\nfunc (S) M(w.T) {}\n",
			"w/w.go":          "//go:build linux\n\npackage w\n\nimport v \"ex/p/x\"\n\ntype Wrong struct{}\n\nfunc (Wrong) M(v.T) {}\n",
			"go.mod":          "module ex\n\ngo 1.24\n",
		}},
		{"an embedded type that a dot import brings", "Base S", ": 2, complete;", map[string]string{
			"types/t.go": "package types\n\ntype Foo struct{}\n\ntype Base struct{}\n\nfunc (Base) M(Foo) {}\n",
			"i/i.go":     "package i\n\nimport . \"ex/types\"\n\ntype I interface{ M(Foo) }\n",
			"s/s.go":     "package s\n\nimport . \"ex/types\"\n\ntype S struct{ Base }\n",
			"go.mod":     "module ex\n\ngo 1.24\n",
		}},
		{"an interface that a dot import brings", "S", ": 1, complete;", map[string]string{
			"types/t.go": "package types\n\ntype R interface{ M(int) }\n",
			"i/i.go":     "package i\n\nimport . \"ex/types\"\n\ntype I interface{ R }\n",
			"s/s.go":     "package s\n\ntype S struct{}\n\nfunc (S) M(int) {}\n",
			"go.mod":     "module ex\n\ngo 1.24\n",
		}},
		{"a name not known keeps the rows of an embedded interface", "Base S?", "not verified", map[string]string{
			"p/x/a.go": "//go:build linux\n\npackage x\n\ntype T struct{}\n\ntype Base struct{}\n\nfunc (Base) M(T) {}\n\ntype R interface{ M(T) }\n",
			"p/x/b.go": "//go:build darwin\n\npackage other\n",
			"i/i.go":   "package i\n\nimport \"ex/p/x\"\n\ntype I interface{ x.R }\n",
			"s/s.go":   "package s\n\nimport w \"ex/p/x\"\n\ntype S struct{}\n\nfunc (S) M(w.T) {}\n",
			"go.mod":   "module ex\n\ngo 1.24\n",
		}},
		{"a name not known keeps the rows of an embedded struct", "Base S", "not verified", map[string]string{
			"p/x/a.go": "//go:build linux\n\npackage x\n\ntype T struct{}\n\ntype Base struct{}\n\nfunc (Base) M(T) {}\n\ntype R interface{ M(T) }\n",
			"p/x/b.go": "//go:build darwin\n\npackage other\n",
			"i/i.go":   "package i\n\nimport w \"ex/p/x\"\n\ntype I interface{ M(w.T) }\n",
			"s/s.go":   "package s\n\nimport \"ex/p/x\"\n\ntype S struct{ x.Base }\n",
			"go.mod":   "module ex\n\ngo 1.24\n",
		}},
		{"an embedded alias of a type group", "Base S", ": 2, complete;", map[string]string{
			"i/i.go": "package i\n\ntype I interface{ M(int) }\n",
			"s/s.go": "package s\n\ntype Base struct{}\n\nfunc (Base) M(int) {}\n\ntype (\n\tA = Base\n)\n\ntype S struct{ A }\n",
			"go.mod": "module ex\n\ngo 1.24\n",
		}},
		{"a name not known keeps the rows behind an alias", "Base S", "not verified", map[string]string{
			"p/x/a.go": "//go:build linux\n\npackage x\n\ntype T struct{}\n\ntype Base struct{}\n\nfunc (Base) M(T) {}\n\ntype R interface{ M(T) }\n",
			"p/x/b.go": "//go:build darwin\n\npackage other\n",
			"i/i.go":   "package i\n\nimport w \"ex/p/x\"\n\ntype I interface{ M(w.T) }\n",
			"s/s.go":   "package s\n\nimport \"ex/p/x\"\n\ntype A = x.Base\n\ntype S struct{ A }\n",
			"go.mod":   "module ex\n\ngo 1.24\n",
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			wantImplementers(t, indexed(t, c.files), "i/i.go::I", c.rows, c.state)
		})
	}
}
