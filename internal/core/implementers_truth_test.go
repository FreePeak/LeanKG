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
	})
	wantImplementers(t, e, "a/a.go::S", "Base Through", ": 2, complete;")
	wantImplementers(t, e, "a/a.go::P", "Dot?", "not verified")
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
