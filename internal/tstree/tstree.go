//go:build tstree

// Package tstree is the CGO tree-sitter tier (build tag `tstree`). The
// default build excludes it; `go build -tags tstree` compiles the bundled
// grammars (smacker/go-tree-sitter vendors the C sources, plus the vendored
// objc and dart grammars in this directory) and the indexer uses tree-sitter
// extraction for the bundled languages.
//
// Coverage: go, rust, ts, tsx, js/jsx, py, java, kotlin and swift come from
// smacker/go-tree-sitter; objective-c, dart and perl from the vendored
// grammars in this directory. Every other registry language (markdown
// included) has no grammar here and stays on the regex tier.
package tstree

import (
	"context"
	"errors"
	"strings"

	"github.com/FreePeak/LeanKG/internal/tstree/dart"
	tsobjc "github.com/FreePeak/LeanKG/internal/tstree/objc"
	tsperl "github.com/FreePeak/LeanKG/internal/tstree/perl"
	sitter "github.com/smacker/go-tree-sitter"
	"github.com/smacker/go-tree-sitter/golang"
	"github.com/smacker/go-tree-sitter/java"
	"github.com/smacker/go-tree-sitter/kotlin"
	"github.com/smacker/go-tree-sitter/python"
	"github.com/smacker/go-tree-sitter/rust"
	tsswift "github.com/smacker/go-tree-sitter/swift"
)

// Grammar returns the tree-sitter language for a registry language id, or nil
// when no grammar is bundled (regex tier only).
func Grammar(lang string) *sitter.Language {
	switch lang {
	case "go":
		return golang.GetLanguage()
	case "rust":
		return rust.GetLanguage()
	case "py":
		return python.GetLanguage()
	case "java":
		return java.GetLanguage()
	case "kotlin":
		return kotlin.GetLanguage()
	case "swift":
		return tsswift.GetLanguage()
	case "objc":
		return tsobjc.GetLanguage()
	case "dart":
		return dart.GetLanguage()
	case "perl":
		return tsperl.GetLanguage()
	}
	return nil // md; TypeScript and JavaScript use internal/jsts in every build
}

// Def is one top-level definition found by the tree-sitter pass.
type Def struct {
	Kind      string // element_type: function, method, type, constructor, constant
	Name      string
	StartLine int // 1-based
	EndLine   int // 1-based
	// Parent is the name of the nearest enclosing definition, empty at file
	// scope. The indexer uses it as the owning type of a member whose name
	// carries no type (dart constructors), so the member's qualified name does
	// not depend on line-based parent detection.
	Parent string
}

// kindSpec maps an AST node Type() to the LeanKG element type. A node kind
// may appear for several grammars; the dedupe is enforced by the map itself.
var kindSpec = map[string]string{
	"function_declaration":       "function", // go, ts, kotlin
	"method_declaration":         "method",   // go, java
	"type_declaration":           "type",     // go
	"function_item":              "function", // rust
	"struct_item":                "type",
	"union_item":                 "type",
	"enum_item":                  "type",
	"trait_item":                 "type",
	"impl_item":                  "impl",
	"mod_item":                   "module",
	"class_declaration":          "type", // ts/js/java/kotlin
	"class_interface":            "type", // objc @interface (also categories)
	"class_implementation":       "type", // objc @implementation (dedupes with @interface)
	"method_definition":          "method",
	"type_alias_declaration":     "type",
	"interface_declaration":      "type",
	"enum_declaration":           "type",
	"abstract_class_declaration": "type",
	"function_definition":        "function", // py, objc (C functions)
	"class_definition":           "type",     // py, dart
	"lambda_expression":          "function", // dart top-level/local functions (body span)
	"class_member_definition":    "method",   // dart methods and getters (body span)
	"mixin_declaration":          "type",     // dart
	"extension_declaration":      "type",     // dart
	// dart constructors and enum values (Rust reference: the generic
	// EntityExtractor maps every constructor node to element_type
	// "constructor"; enum constants are value members like properties are).
	// A constructor is a class member, so qualify() prefixes it with the
	// enclosing type ("<file>::Factory.named") exactly like a method.
	"constructor_signature":                     "constructor",
	"constant_constructor_signature":            "constructor",
	"factory_constructor_signature":             "constructor",
	"redirecting_factory_constructor_signature": "constructor",
	"enum_constant":                             "constant",
	"constructor_declaration":                   "constructor", // java, kotlin
	// perl (ts-parser-perl node names, issue #61). A package/class head is a
	// type like every other grammar's class construct; `sub` is a definition
	// even with no body (a forward declaration). use/require are the imports
	// the regex tier already reports, kept so the tree tier does not lose
	// them.
	"package_statement":                "type",
	"class_statement":                  "type",
	"subroutine_declaration_statement": "function",
	"method_declaration_statement":     "method",
	"use_statement":                    "import",
	"require_expression":               "import",
	"annotation_type_declaration":      "type",
	"object_declaration":               "type",     // kotlin
	"func_declaration":                 "function", // swift
	"struct_declaration":               "type",
	"protocol_declaration":             "type", // swift, objc
	"actor_declaration":                "type",
	"protocol_function_declaration":    "function",    // swift
	"init_declaration":                 "constructor", // swift
}

// maxNesting bounds the open brackets, and the open angle brackets of one
// statement, of a file handed to the C parser. On deeper unbalanced input its
// error recovery takes quadratic time or worse and does not stop for a
// cancelled context. Brackets quoted on one line are not counted; real code
// stays far below the bound. The walker bounds the file size.
const maxNesting = 1000

// refuse says why src must not reach the C parser, nil when it may.
func refuse(src []byte) error {
	brackets, angles := 0, 0
	for i := 0; i < len(src); i++ {
		switch src[i] {
		case '\\':
			i++
		case '"', '\'':
			i = closingQuote(src, i)
		case 0:
			return errors.New("tstree: binary content")
		case '(', '[':
			brackets++
		case ')', ']':
			brackets = max(0, brackets-1)
		case '{':
			brackets, angles = brackets+1, 0
		case '}':
			brackets, angles = max(0, brackets-1), 0
		case ';':
			angles = 0
		case '<':
			angles++
		case '>':
			angles = max(0, angles-1)
		}
		if brackets > maxNesting || angles > maxNesting {
			return errors.New("tstree: nesting too deep")
		}
	}
	return nil
}

// closingQuote is where the quote opened at i closes on its line, i when it
// does not. It is linear over a file: a quote left open has no later one of its
// kind on the line.
func closingQuote(src []byte, i int) int {
	for j := i + 1; j < len(src) && src[j] != '\n'; j++ {
		switch src[j] {
		case '\\':
			j++
		case src[i]:
			return j
		}
	}
	return i
}

// parse parses src as lang with a parser of its own and returns the tree. A
// nil tree with a nil error means no grammar is bundled for lang. ctx bounds
// the parse: a cancelled ctx returns its error and stops the grammar.
//
// The parser is never shared. A tree-sitter parser carries mutable state and a
// cancellation flag, so one parser used from two goroutines races, and a
// cancelled parse would poison the next one. The tree is independent of the
// parser once built, so the parser is closed as parse returns.
func parse(ctx context.Context, src []byte, lang string) (*sitter.Tree, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	g := Grammar(lang)
	if g == nil {
		return nil, nil
	}
	if err := refuse(src); err != nil {
		return nil, err
	}
	p := sitter.NewParser()
	defer p.Close()
	p.SetLanguage(g)
	return p.ParseCtx(ctx, nil, src)
}

// Extract parses src as lang and returns definition elements. Languages with
// no bundled grammar return nil, nil, and the caller falls back to regex. A
// parse that ctx stops returns ctx's error.
func Extract(ctx context.Context, src []byte, lang string) ([]Def, error) {
	tree, err := parse(ctx, src, lang)
	if err != nil || tree == nil {
		return nil, err
	}
	// The C tree is freed now, not when the collector gets to its finalizer.
	defer tree.Close()
	return definitions(tree.RootNode(), src, lang), nil
}

// ExtractAll is Extract and ExtractCalls from one parse.
func ExtractAll(ctx context.Context, src []byte, lang string) ([]Def, []Call, error) {
	tree, err := parse(ctx, src, lang)
	if err != nil || tree == nil {
		return nil, nil, err
	}
	defer tree.Close()
	root := tree.RootNode()
	return definitions(root, src, lang), calls(root, src, lang), nil
}

// definitions is the definitions under root.
func definitions(root *sitter.Node, src []byte, lang string) []Def {
	var out []Def
	var walk func(n *sitter.Node, parentType, parentName string, depth int)
	const limit = 64
	walk = func(n *sitter.Node, parentType, parentName string, depth int) {
		if n == nil || depth > limit {
			return
		}
		if et, ok := kindSpec[n.Type()]; ok && !suppressed(parentType, n.Type()) {
			name := nameOf(n, src)
			// A Go method's identity is its RECEIVER plus its name, and a Go
			// type's name lives on the type_spec/type_alias child rather than
			// on the type_declaration node. Neither shape is the generic
			// "name field" the other grammars use, so both are resolved here
			// (see goDefName): without them the grammar tier dropped every
			// Go type and merged same-named methods across types, so the same
			// repository indexed under `-tags tstree` answered DIFFERENT
			// qualified names than the shipped CGO-free build.
			owner := parentName
			if name == "" {
				name = goDefName(n, src)
			}
			if owner == "" {
				owner = goReceiverType(n, src)
			}
			if name != "" {
				out = append(out, Def{
					Kind:      et,
					Name:      name,
					StartLine: int(n.StartPoint().Row) + 1,
					EndLine:   int(n.EndPoint().Row) + 1,
					Parent:    owner,
				})
				parentName = name
			}
		}
		for i := 0; i < int(n.NamedChildCount()); i++ {
			walk(n.NamedChild(i), n.Type(), parentName, depth+1)
		}
	}
	walk(root, "", "", 0)
	switch lang {
	case "java", "kotlin", "swift":
		// Same-named members are overloads, each a definition of its own.
		return out
	}
	// Dedupe by kind+OWNER+name, keeping the widest span: objc and dart declare
	// a member in one place (@interface, abstract member) and define it in
	// another (@implementation, override), and only the definition carries the
	// real end line. The owner is in the key because a Go method's identity
	// is its receiver plus its name: keyed by name alone, `A.String` and
	// `B.String` collapsed into one definition.
	at := map[string]int{}
	var uniq []Def
	for _, d := range out {
		key := d.Kind + "\x1f" + d.Parent + "\x1f" + d.Name
		i, ok := at[key]
		if !ok {
			at[key] = len(uniq)
			uniq = append(uniq, d)
			continue
		}
		if d.EndLine-d.StartLine > uniq[i].EndLine-uniq[i].StartLine {
			uniq[i] = d
		}
	}
	return uniq
}

// suppressed hides node kinds a grammar reuses for a non-definition: in the
// objc grammar a property's type annotation is a struct_declaration
// (@property NSString *name parses as property_declaration > struct_declaration),
// which is a type reference, not a definition.
func suppressed(parentType, nodeType string) bool {
	return parentType == "property_declaration" && nodeType == "struct_declaration"
}

// nameOf extracts the definition name: dart constructors resolve through
// dartConstructorName, perl use-statements through their "module" field,
// everything else prefers the named "name" field, else the first
// identifier-like child.
func nameOf(n *sitter.Node, src []byte) string {
	switch n.Type() {
	case "init_declaration":
		return "init"
	case "constructor_signature", "constant_constructor_signature",
		"factory_constructor_signature", "redirecting_factory_constructor_signature":
		return dartConstructorName(n, src)
	case "use_statement":
		// perl fields the module in its own "module" field; the generic
		// "name" lookup below would miss it.
		if m := n.ChildByFieldName("module"); m != nil {
			return strings.TrimSpace(m.Content(src))
		}
		return ""
	}
	if name := n.ChildByFieldName("name"); name != nil {
		return strings.TrimSpace(name.Content(src))
	}
	return firstIdentifierLike(n, src)
}

// goDefName resolves the name of a Go definition whose name is not on the node
// itself.
//
// A Go type declaration is `type_declaration > type_spec > type_identifier`,
// and the type's name is on the type_spec (or, for an alias, on the
// type_alias). The type_declaration node has no "name" field, so the generic
// lookup above returns nothing and the type was dropped from the graph
// entirely — measured on this repository's 260 Go files, the grammar tier
// indexed 33 types where the regex tier found 533.
//
// A grouped declaration (`type ( A struct{}; B struct{} )`) puts one
// type_spec per member, so the name is taken from the FIRST spec; the
// remaining specs are separate definitions of their own (the walk descends
// into them).
func goDefName(n *sitter.Node, src []byte) string {
	switch n.Type() {
	case "type_declaration":
		for i := 0; i < int(n.NamedChildCount()); i++ {
			c := n.NamedChild(i)
			switch c.Type() {
			case "type_spec", "type_alias":
				if name := c.ChildByFieldName("name"); name != nil {
					return strings.TrimSpace(name.Content(src))
				}
			}
		}
	}
	return ""
}

// goReceiverType resolves the owning type of a Go method from its receiver:
// `func (a *A) String()` names A. The receiver is a parameter list, so the
// type is the identifier inside it (`*A` and `A` both yield A).
//
// Without it a Go method had no owner, so its qualified name was
// `<file>::String` instead of `<file>::A.String` — and two types' methods
// with the same name were indistinguishable.
func goReceiverType(n *sitter.Node, src []byte) string {
	if n.Type() != "method_declaration" {
		return ""
	}
	recv := n.ChildByFieldName("receiver")
	if recv == nil {
		return ""
	}
	var found string
	var find func(*sitter.Node, int)
	find = func(x *sitter.Node, depth int) {
		if x == nil || depth > 6 || found != "" {
			return
		}
		if x.Type() == "type_identifier" {
			found = strings.TrimSpace(x.Content(src))
			return
		}
		for i := 0; i < int(x.NamedChildCount()); i++ {
			find(x.NamedChild(i), depth+1)
		}
	}
	find(recv, 0)
	return found
}

// dartConstructorName resolves the constructor's own member name, without the
// class: "Factory.named" yields "named", a default "Factory()" yields
// "Factory", "const Factory.zero()" and "factory Factory.create()" yield
// "zero"/"create". The grammar fields the class name as "name" (and, for named
// constructors, the dot as well), so the plain name-field lookup would return
// the class name for every form.
func dartConstructorName(n *sitter.Node, src []byte) string {
	// constant_constructor_signature wraps the dotted name in a qualified
	// node ("Factory.zero") instead of fielding identifiers.
	for i := 0; i < int(n.NamedChildCount()); i++ {
		if c := n.NamedChild(i); c.Type() == "qualified" {
			return lastIdentifier(c, src)
		}
	}
	last := ""
	for i := 0; i < int(n.NamedChildCount()); i++ {
		switch c := n.NamedChild(i); c.Type() {
		case "identifier":
			last = strings.TrimSpace(c.Content(src))
		case "formal_parameter_list":
			// Everything after the parameters belongs to the body or to a
			// redirecting-factory target ("= Other.parse").
			return last
		}
	}
	return last
}

// lastIdentifier returns the text of the last identifier in a subtree.
func lastIdentifier(n *sitter.Node, src []byte) string {
	last := ""
	for i := 0; i < int(n.NamedChildCount()); i++ {
		c := n.NamedChild(i)
		if c.Type() == "identifier" {
			last = strings.TrimSpace(c.Content(src))
			continue
		}
		if id := lastIdentifier(c, src); id != "" {
			last = id
		}
	}
	return last
}

// firstIdentifierLike resolves names for grammars without a "name" field:
// objc protocol/class heads carry the name as their first identifier child;
// an objc selector method (- (void)setName:(NSString *)n age:(int)a) carries
// the selector parts as identifier children interleaved with method_parameter
// children, which join to "setName:age:" (the Rust selector format).
//
// The declarator is resolved before the identifier scan: a C function whose
// return type is a typedef name (static NSString *describe(void)) has a
// type_identifier child, which contains "identifier" and would otherwise win
// the scan over the function_declarator holding the function's own name.
func firstIdentifierLike(n *sitter.Node, src []byte) string {
	children := make([]*sitter.Node, 0, n.NamedChildCount())
	for i := 0; i < int(n.NamedChildCount()); i++ {
		children = append(children, n.NamedChild(i))
	}
	if name := objcSelector(children, src); name != "" {
		return name
	}
	for _, c := range children {
		if strings.Contains(c.Type(), "declarator") {
			if name := firstIdentifierLike(c, src); name != "" {
				return name
			}
		}
	}
	for _, c := range children {
		if strings.Contains(c.Type(), "identifier") {
			return strings.TrimSpace(c.Content(src))
		}
	}
	if name := signatureName(children, src); name != "" {
		return name
	}
	return ""
}

// objcSelector joins the identifier parts of an objc method node. A method
// with parameters is a selector ("setName:age:"); one without is a plain name
// ("sayHello"). method_type only appears in the objc grammar.
func objcSelector(children []*sitter.Node, src []byte) string {
	if !hasChildType(children, "method_type") {
		return ""
	}
	var sel strings.Builder
	ids, params := 0, 0
	for _, c := range children {
		switch c.Type() {
		case "identifier":
			if ids > 0 {
				sel.WriteString(":")
			}
			sel.WriteString(strings.TrimSpace(c.Content(src)))
			ids++
		case "method_parameter":
			params++
		}
	}
	if ids == 0 {
		return ""
	}
	if params == 0 {
		return sel.String()
	}
	return sel.String() + ":"
}

// signatureName resolves dart definitions, whose body-carrying containers
// (lambda_expression for functions, class_member_definition for members) hold
// the name in a nested signature node. The container node types must be
// dart-only shapes so no other grammar reaching nameOf can misresolve.
func signatureName(children []*sitter.Node, src []byte) string {
	for _, c := range children {
		switch c.Type() {
		// "declaration" is the dart wrapper around an abstract member's
		// function_signature; it never resolves on its own (a field's
		// declaration holds an initialized_identifier_list, not a signature).
		// constructor_signature and factory_constructor_signature are absent on
		// purpose: their name field is the class name, which would emit a
		// second element colliding with the class itself.
		case "method_signature", "function_signature", "getter_signature",
			"setter_signature", "declaration":
			if name := c.ChildByFieldName("name"); name != nil {
				return strings.TrimSpace(name.Content(src))
			}
			inner := make([]*sitter.Node, 0, c.NamedChildCount())
			for i := 0; i < int(c.NamedChildCount()); i++ {
				inner = append(inner, c.NamedChild(i))
			}
			if name := signatureName(inner, src); name != "" {
				return name
			}
		}
	}
	return ""
}

func hasChildType(children []*sitter.Node, t string) bool {
	for _, c := range children {
		if c.Type() == t {
			return true
		}
	}
	return false
}
