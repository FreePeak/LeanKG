package jsts

// This file is the whole interface between a parser and the resolver
// (internal/index/tsgraph.go): Parse(src, jsx, typed) returns a File, and the resolver
// reads nothing else of the source. A parser that replaces this one fills the
// same fields and keeps these promises:
//
//   - Lines count from 1. Def.Kind is "function", "method", "class" or
//     "constant"; a "method" has its class or object in Owner, and that
//     definition spans it.
//   - Symbols are the declarations that are no definition: interfaces, type
//     aliases and enums, and the constants of the module that a call, "new", a
//     tagged template or an object gives a value and that are exported or used.
//     A function body written in such a value is no definition: it is the
//     constant's.
//   - Ref.Def is the innermost definition around the use, -1 at module level,
//     and -2-i inside Symbols[i] and no definition.
//     Ref.Bind is what a bare name is, or what the receiver of a member is;
//     for Field and Typed, Bind.Type is the class as written.
//   - Exports keys are the exported names; Types holds those of them that a
//     type position reads instead (an interface, a type alias, an enum).
//   - The default export is "default" in Exports, "module.exports =" and
//     "export =" are "=".
//   - What cannot be told is said so (Unbound, Loose, Unknown), never guessed.
//   - Incomplete is set whenever any text was not read as what it is. Parse
//     returns for every input, in bounded steps, and never panics.
//   - No string of a File is a slice of src.

// BindKind says what a name stands for where it is used.
type BindKind uint8

const (
	Unbound  BindKind = iota // no declaration in this file
	Local                    // a parameter or variable
	Defined                  // a definition of this file
	Imported                 // a name of another module
	Loose                    // destructured from a value this file cannot see into
	Declared                 // an interface, type alias or enum of this file
)

// Binding is the declaration behind a name.
type Binding struct {
	Kind BindKind
	// Made is, 1-based, the File.Exprs a variable was set from (Local), or that
	// it was destructured from (Loose).
	Made int32  // beside Kind, so that a use grows by nothing
	Def  int    // Defined: index into File.Defs. Declared: into File.Symbols. Local, Loose: 1 + index into File.Values, 0 for none
	Spec string // Imported: the module specifier
	Name string // Imported: the exported name ("default", "*" for the module); Loose: the property
	Type string // Local: the class named by an annotation or "new"
}

// Def is one definition.
type Def struct {
	Kind, Name, Owner string // Kind: function, method, class or constant; Owner: class or object of a member
	Start, End        int    // lines
	// Returned: a member of an object that Owner returns or a tag is given, not
	// of Owner itself. Tag: a service tag of the "effect" library. Replaced: the
	// object it is written in may hold another value under its name.
	Returned, Tag, Replaced bool
	Static                  bool // a static method, no member of an instance
}

// Symbol is a declaration that is no definition.
type Symbol struct {
	Kind, Name string // Kind: type or constant; "" for one that was dropped
	Start, End int    // lines
	// Bases is what an interface extends, or an intersection alias holds.
	Bases []Binding
	// Both: a type whose name is a value too, in one scope, and Member: of a
	// namespace. The value is the definition Def, or the constant symbol Twin,
	// each counted from 1 and 0 for neither, when the type is no element.
	Def, Twin    int32
	Both, Member bool
	// Data: an exported constant that is an array or one literal, which is read
	// in more ways than are walked.
	Data bool
}

// Value is what is known of a variable of the module, or default export, that no
// definition holds.
type Value struct {
	// Specs are the modules its value takes names from, nil when its call may
	// run code of the project whatever they are.
	Specs []string
	Runs  bool  // a call of it may run code of the project
	Sym   int32 // 1-based into File.Symbols: the constant that declares it, 0 for none
}

// RecvKind says what stands before the dot of a member use.
type RecvKind uint8

const (
	Bare    RecvKind = iota // no receiver
	This                    // this.Name, or super.Name with Super set
	Named                   // x.Name, x bound as Ref.Bind
	Field                   // this.x.Name, x typed Ref.Bind.Type
	Typed                   // new T().Name
	Unknown                 // any other expression
)

// Side says whether the class member around a "this" is static.
type Side uint8

const (
	AnySide      Side = iota // no member that was read holds it
	InstanceSide             // "this" is an instance
	StaticSide               // "this" is the class
)

// Stored is a function, or what may be one, put under a property name: a key of
// an object, or an export of an object. The name is another name of it.
type Stored struct {
	Name string
	Ref  int // index into File.Refs; -1: Exports[Name], which is no use
}

// Ref is one use of a name. A run holds one per use of a whole file, so a field
// that only one RecvKind reads is shared with another.
type Ref struct {
	Line   int
	Def    int // innermost definition holding the use, -1 at module level
	Name   string
	Call   bool // a call, a "new" or a JSX element
	Write  bool // a property that is assigned to, not read
	Super  bool
	Type   bool // a name in a type: it is looked up among the types
	Static bool // written in a type, so it runs nothing; also "typeof x", a value
	// Rewritten: Named, the file writes this member of what the receiver holds.
	Rewritten bool
	RecvKind  RecvKind
	Side      Side    // This: of the member around the use
	Bind      Binding // Bare: what Name is; Named, Field, Typed: what the receiver is
	Via       string  // Named: the middle name of x.Via.Name; This: the enclosing class or object
}

// Handed is a use whose value is given on: to the call or element Refs[Into] as
// an argument, or as the attribute Prop; Into -1: in a returned array.
type Handed struct {
	Ref, Into int
	Prop      string
}

// Decorated is one decorator of the method Defs[Def].
type Decorated struct {
	Def  int
	Name string
}

// File is what one source file declares and uses.
type File struct {
	Defs   []Def
	Refs   []Ref
	Stored []Stored
	Handed []Handed // only of uses that may be of a definition
	// Decorated is the decorators of the methods, by name as written.
	Decorated []Decorated
	Exports   map[string]Binding // exported name -> what it is
	Stars     []string           // "export * from" specifiers
	Extends   map[string]Binding // class -> its base class
	// Implements is what a class names after "implements".
	Implements map[string][]Binding
	Symbols    []Symbol
	Types      map[string]Binding // exported name -> the type it is
	// Instances is, by exported name, the class a value is surely one of: a
	// "new C()", under no annotation or under C.
	Instances map[string]Binding
	// Sites and Made are filled by ParseSites only (site.go). Made is what gave
	// each exported variable its value.
	Sites []Site
	Made  map[string]*Chain
	// SitesLost: not every site was recorded.
	SitesLost bool
	// Props is the place of each parameter that a constructor keeps as a field,
	// by "Class.field"; Supers the calls of a base constructor with a constant.
	Props  map[string]int
	Supers []Super
	// Values is what Binding.Def of a Local or Loose binding names.
	Values []Value
	// See returned.go. Returns is by definition, into Objects.
	Exprs    []Expr
	Objects  []Object
	Returns  map[int]int
	Provides []Provide
	// Incomplete: text was not read, so anything above may be missing.
	Incomplete bool
	// Module: it imports or exports, so what it declares is seen elsewhere only
	// through an import. LeftOut: it has more types and constants than Symbols
	// holds. Augments: it has a "declare global" block, which is seen without one.
	Module, LeftOut, Augments bool
}
