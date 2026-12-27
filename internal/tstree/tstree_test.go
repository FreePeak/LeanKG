//go:build tstree

package tstree

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	sitter "github.com/smacker/go-tree-sitter"
)

// TestGrammarCoverage pins the bundled grammar set. objc, dart and perl arrive
// from the vendored grammars in this directory (smacker ships none of them);
// markdown has no definition-kind grammar and must stay on the regex tier.
func TestGrammarCoverage(t *testing.T) {
	for _, lang := range []string{"go", "rust", "py", "java", "kotlin", "swift", "objc", "dart", "perl"} {
		if Grammar(lang) == nil {
			t.Errorf("no grammar bundled for %s", lang)
		}
	}
	// internal/jsts reads the script languages, so no grammar is linked for them.
	for _, lang := range []string{"md", "ts", "tsx", "js", "jsx"} {
		if Grammar(lang) != nil {
			t.Errorf("%s must not claim a tree-sitter grammar", lang)
		}
	}
}

const objcFixture = `#import <Foundation/Foundation.h>

@protocol Greeter
- (void)greet;
@end

@interface Person : NSObject <Greeter>
@property (nonatomic, copy) NSString *name;
- (void)sayHello;
@end

@implementation Person
- (void)sayHello {
    NSLog(@"Hi");
}
- (void)setName:(NSString *)name age:(int)age {
    _name = name;
}
@end

int main(int argc, char *argv[]) {
    return 0;
}

static NSString *describe(void) {
    return @"x";
}
`

// TestExtractObjC pins objective-c definitions: @protocol/@interface heads
// (the @implementation head folds into the class element), methods declared
// and defined — including the "setName:age:" selector form — and C functions
// whose names resolve through their function_declarator, including one whose
// return type is a typedef name (the declarator must win over the
// type_identifier child).
func TestExtractObjC(t *testing.T) {
	defs, err := Extract(context.Background(), []byte(objcFixture), "objc")
	if err != nil {
		t.Fatal(err)
	}
	// Person and sayHello are declared in the @interface and defined in the
	// @implementation; the widest span wins, so both point at the definition.
	want := []Def{
		{Kind: "type", Name: "Greeter", StartLine: 3, EndLine: 5},
		{Kind: "method", Name: "greet", Parent: "Greeter", StartLine: 4, EndLine: 4},
		{Kind: "type", Name: "Person", StartLine: 12, EndLine: 19},
		{Kind: "method", Name: "sayHello", Parent: "Person", StartLine: 13, EndLine: 15},
		{Kind: "method", Name: "setName:age:", Parent: "Person", StartLine: 16, EndLine: 18},
		{Kind: "function", Name: "main", StartLine: 21, EndLine: 23},
		{Kind: "function", Name: "describe", StartLine: 25, EndLine: 27},
	}
	assertDefs(t, defs, want)
}

const dartFixture = `import 'dart:math';

abstract class Animal {
  void speak();
}

class Dog extends Animal {
  @override
  void speak() => print('woof');
  int legs() { return 4; }
  Dog();
  Dog.named(int legs);
  factory Dog.puppy() => Dog();
  const Dog.other();
}

mixin Swimmer {
  void swim() {}
}

enum Color { red, green, blue }

extension AnimalX on Animal {
  String get tag => 'x';
}

int add(int a, int b) {
  return a + b;
}
`

// TestExtractDart pins dart definitions: classes, mixins, enums, extensions,
// top-level functions, methods, getters, constructors (default, named,
// factory and const — named after the constructor, without the class) and
// enum constants. Every constructor node maps to element type "constructor"
// like the Rust reference; enum constants map to "constant".
func TestExtractDart(t *testing.T) {
	defs, err := Extract(context.Background(), []byte(dartFixture), "dart")
	if err != nil {
		t.Fatal(err)
	}
	// Animal.speak (abstract member) and Dog.speak (override) are DIFFERENT
	// methods on different owners, so both are extracted — the dedupe key
	// carries the owner, so one cannot swallow the other. Before that, the
	// pair collapsed into a single `speak` and Dog's override was lost from
	// the graph entirely; legs/swim/tag/add keep their bodies.
	want := []Def{
		{Kind: "type", Name: "Animal", StartLine: 3, EndLine: 5},
		{Kind: "method", Name: "speak", Parent: "Animal", StartLine: 4, EndLine: 4},
		{Kind: "type", Name: "Dog", StartLine: 7, EndLine: 15},
		{Kind: "method", Name: "speak", Parent: "Dog", StartLine: 9, EndLine: 9},
		{Kind: "method", Name: "legs", Parent: "Dog", StartLine: 10, EndLine: 10},
		{Kind: "constructor", Name: "Dog", Parent: "Dog", StartLine: 11, EndLine: 11},
		{Kind: "constructor", Name: "named", Parent: "Dog", StartLine: 12, EndLine: 12},
		{Kind: "constructor", Name: "puppy", Parent: "Dog", StartLine: 13, EndLine: 13},
		{Kind: "constructor", Name: "other", Parent: "Dog", StartLine: 14, EndLine: 14},
		{Kind: "type", Name: "Swimmer", StartLine: 17, EndLine: 19},
		{Kind: "method", Name: "swim", Parent: "Swimmer", StartLine: 18, EndLine: 18},
		{Kind: "type", Name: "Color", StartLine: 21, EndLine: 21},
		{Kind: "constant", Name: "red", Parent: "Color", StartLine: 21, EndLine: 21},
		{Kind: "constant", Name: "green", Parent: "Color", StartLine: 21, EndLine: 21},
		{Kind: "constant", Name: "blue", Parent: "Color", StartLine: 21, EndLine: 21},
		{Kind: "type", Name: "AnimalX", StartLine: 23, EndLine: 25},
		{Kind: "method", Name: "tag", Parent: "AnimalX", StartLine: 24, EndLine: 24},
		{Kind: "function", Name: "add", StartLine: 27, EndLine: 29},
	}
	assertDefs(t, defs, want)
}

// Perl fixtures live in testdata/perl rather than inline: the modern one is
// built around a multi-line heredoc, whose terminator lines make both
// embedding it in a raw string and counting spans inside one confusing.
//
// inventory.pm is classic Perl (packages, use, subs, nested blocks).
// modern.pm is the issue-#61 set of constructs the previous (ganezdragon)
// grammar mis-parsed: subroutine attributes and prototypes, an experimental
// signature, a `method` with a defaulting parameter, a versioned package and
// a versioned `use`, postfix dereferencing, a heredoc with interpolation,
// `//` defined-or and a body-less forward declaration.
func TestExtractPerl(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("testdata", "perl", "inventory.pm"))
	if err != nil {
		t.Fatal(err)
	}
	defs, err := Extract(context.Background(), src, "perl")
	if err != nil {
		t.Fatal(err)
	}
	// No ERROR/MISSING nodes: a clean parse is the core of issue #61 — an
	// ERROR node hides every sub/package under it from the walk.
	want := []Def{
		{Kind: "type", Name: "Warehouse::Inventory", StartLine: 1, EndLine: 1},
		{Kind: "import", Name: "strict", StartLine: 3, EndLine: 3},
		{Kind: "import", Name: "warnings", StartLine: 4, EndLine: 4},
		{Kind: "import", Name: "List::Util", StartLine: 5, EndLine: 5},
		{Kind: "function", Name: "new", StartLine: 7, EndLine: 10},
		{Kind: "function", Name: "total_value", StartLine: 12, EndLine: 16},
		{Kind: "type", Name: "Warehouse::Report", StartLine: 18, EndLine: 18},
		{Kind: "function", Name: "format_line", StartLine: 20, EndLine: 28},
	}
	assertDefs(t, defs, want)
}

// TestExtractPerlModernConstructs pins the shapes the previous grammar could
// not parse (issue #61): the fixture parses clean with the vendored
// ts-parser-perl grammar and every definition survives with real end lines,
// including the body-less forward declaration (end == start) and a sub whose
// body contains a multi-line heredoc.
func TestExtractPerlModernConstructs(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("testdata", "perl", "modern.pm"))
	if err != nil {
		t.Fatal(err)
	}
	defs, err := Extract(context.Background(), src, "perl")
	if err != nil {
		t.Fatal(err)
	}
	if bad := firstBadNode(src, "perl"); bad != "" {
		t.Fatalf("grammar produced %s; extraction would silently drop definitions under it", bad)
	}
	want := []Def{
		{Kind: "type", Name: "Billing::Invoice", StartLine: 8, EndLine: 8},
		{Kind: "import", Name: "strict", StartLine: 10, EndLine: 10},
		{Kind: "import", Name: "warnings", StartLine: 11, EndLine: 11},
		{Kind: "import", Name: "List::Util", StartLine: 12, EndLine: 12},
		{Kind: "import", Name: "experimental", StartLine: 13, EndLine: 13},
		{Kind: "function", Name: "_fmt_amount", StartLine: 17, EndLine: 20},
		{Kind: "function", Name: "legacy_total", StartLine: 22, EndLine: 26},
		{Kind: "method", Name: "render", StartLine: 28, EndLine: 35},
		{Kind: "function", Name: "render_all", StartLine: 37, EndLine: 37},
	}
	assertDefs(t, defs, want)
}

// firstBadNode returns the first ERROR or MISSING node of a parse, "" when
// the tree is clean.
func firstBadNode(src []byte, lang string) string {
	tree, err := parse(context.Background(), src, lang)
	if err != nil || tree == nil {
		return ""
	}
	var bad string
	var walk func(n *sitter.Node)
	walk = func(n *sitter.Node) {
		if n == nil || bad != "" {
			return
		}
		if n.Type() == "ERROR" || n.IsMissing() {
			bad = n.Type()
			return
		}
		for i := 0; i < int(n.ChildCount()); i++ {
			walk(n.Child(i))
		}
	}
	walk(tree.RootNode())
	return bad
}

// assertDefs compares the extracted set as a whole, so a fixture that grows an
// unexpected definition (or loses one) fails loudly instead of silently
// passing a subset check.
//
// The key carries the OWNER as well as the kind and the name: a member's
// identity is its owner plus its name, so `Animal.speak` and `Dog.speak` are
// two definitions, not one. Keying by name alone would silently drop one.
func assertDefs(t *testing.T, got, want []Def) {
	t.Helper()
	key := func(d Def) string { return d.Kind + " " + d.Parent + " " + d.Name }
	byKey := map[string]Def{}
	for _, d := range got {
		byKey[key(d)] = d
	}
	for _, w := range want {
		g, ok := byKey[key(w)]
		if !ok {
			t.Errorf("missing def %s %q (owner %q) (got %s)", w.Kind, w.Name, w.Parent, formatDefs(got))
			continue
		}
		if g.StartLine != w.StartLine || g.EndLine != w.EndLine {
			t.Errorf("%s %q (owner %q) lines = %d..%d, want %d..%d", w.Kind, w.Name, w.Parent, g.StartLine, g.EndLine, w.StartLine, w.EndLine)
		}
		delete(byKey, key(w))
	}
	for _, extra := range byKey {
		t.Errorf("unexpected def %s %q (owner %q) at lines %d..%d", extra.Kind, extra.Name, extra.Parent, extra.StartLine, extra.EndLine)
	}
}

func formatDefs(defs []Def) string {
	var parts []string
	for _, d := range defs {
		parts = append(parts, d.Kind+" "+d.Name+"@"+strconv.Itoa(d.StartLine)+"-"+strconv.Itoa(d.EndLine))
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

const objcJunkFixture = `@interface Widget (Extras)
@end

@interface Widget : NSObject
@property (nonatomic) NSInteger count;
@end

@implementation Widget
- (void)run {
    void (^block)(void) = ^{
        NSLog(@"x");
    };
    block();
}
@end

typedef struct { int x; } Pair;
enum Kind { A, B };
`

const dartJunkFixture = `final topVar = 3;

class Factory {
  Factory();
  Factory.named(int x);
  factory Factory.create() => Factory();
  static const int limit = 5;
  final Function closer = () => 1;
}

void main() {
  var f = (int x) => x * 2;
  [1, 2].map((e) => e + 1);
  int inner() => 7;
  print(inner());
}
`

// TestExtractIgnoresNonDefinitions pins that nodes which merely reference or
// annotate a definition never become elements: objc property type annotations
// and blocks, the category head that folds into its class, dart fields, static
// members and anonymous closures. Dart constructors are definitions (see
// TestExtractDart), but the class name, default arguments and redirecting
// targets around them are not.
func TestExtractIgnoresNonDefinitions(t *testing.T) {
	objcDefs, err := Extract(context.Background(), []byte(objcJunkFixture), "objc")
	if err != nil {
		t.Fatal(err)
	}
	assertDefs(t, objcDefs, []Def{
		{Kind: "type", Name: "Widget", StartLine: 8, EndLine: 15},
		{Kind: "method", Name: "run", Parent: "Widget", StartLine: 9, EndLine: 14},
	})

	dartDefs, err := Extract(context.Background(), []byte(dartJunkFixture), "dart")
	if err != nil {
		t.Fatal(err)
	}
	assertDefs(t, dartDefs, []Def{
		{Kind: "type", Name: "Factory", StartLine: 3, EndLine: 9},
		{Kind: "constructor", Name: "Factory", Parent: "Factory", StartLine: 4, EndLine: 4},
		{Kind: "constructor", Name: "named", Parent: "Factory", StartLine: 5, EndLine: 5},
		{Kind: "constructor", Name: "create", Parent: "Factory", StartLine: 6, EndLine: 6},
		{Kind: "function", Name: "main", StartLine: 11, EndLine: 16},
		{Kind: "function", Name: "inner", Parent: "main", StartLine: 14, EndLine: 14},
	})
}

const objcCallFixture = `@implementation Greeter
- (void)sayHello {
    [self setup];
    [logger log:@"hi" level:1];
    [[Foo alloc] init];
    [bar];
}
- (void)setup {}
- (void)log:(NSString *)msg level:(int)lvl {}
@end
`

// TestExtractCallsObjC pins the message-send call walk: one call per
// message_expression, the selector as the target (keywords joined with ":")
// and the enclosing method as the caller. A bare receiver ([bar]) has no
// selector and yields no call.
func TestExtractCallsObjC(t *testing.T) {
	calls, err := ExtractCalls(context.Background(), []byte(objcCallFixture), "objc")
	if err != nil {
		t.Fatal(err)
	}
	want := []Call{
		{Caller: "sayHello", Callee: "setup", Line: 3},
		{Caller: "sayHello", Callee: "log:level:", Line: 4},
		{Caller: "sayHello", Callee: "alloc", Line: 5},
		{Caller: "sayHello", Callee: "init", Line: 5},
	}
	// The walk is pre-order, so a nested send is visited before its receiver;
	// compare as a set.
	sort.Slice(calls, func(i, j int) bool {
		if calls[i].Line != calls[j].Line {
			return calls[i].Line < calls[j].Line
		}
		return calls[i].Callee < calls[j].Callee
	})
	if len(calls) != len(want) {
		t.Fatalf("calls = %v, want %v", calls, want)
	}
	for i, w := range want {
		if calls[i] != w {
			t.Errorf("call[%d] = %+v, want %+v", i, calls[i], w)
		}
	}
}

// TestExtractCallsOtherLanguages pins that only the languages with a call
// walk produce calls; everything else returns nil so the caller keeps its
// non-grammar behavior.
func TestExtractCallsOtherLanguages(t *testing.T) {
	for _, lang := range []string{"go", "dart", "swift", "py"} {
		calls, err := ExtractCalls(context.Background(), []byte("func main() { helper() }\n"), lang)
		if err != nil {
			t.Fatalf("%s: %v", lang, err)
		}
		if len(calls) != 0 {
			t.Errorf("%s: calls = %v, want none", lang, calls)
		}
	}
}

// TestExtractDartConstructorParent pins Def.Parent: a constructor's name is
// the constructor, not the class, so the enclosing definition name is what
// lets the indexer qualify it ("<file>::Box.named") even when the class body
// sits on a single line and line-based parent detection finds no parent.
func TestExtractDartConstructorParent(t *testing.T) {
	defs, err := Extract(context.Background(), []byte("class Box { Box(); Box.named(); }\n"), "dart")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, d := range defs {
		got[d.Kind+" "+d.Name] = d.Parent
	}
	want := map[string]string{"type Box": "", "constructor Box": "Box", "constructor named": "Box"}
	for k, w := range want {
		g, ok := got[k]
		if !ok {
			t.Errorf("missing def %q, got %v", k, got)
			continue
		}
		if g != w {
			t.Errorf("parent of %q = %q, want %q", k, g, w)
		}
	}
}
