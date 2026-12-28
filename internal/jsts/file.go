package jsts

// This file is the whole interface between a parser and the resolver
// (internal/index/tsgraph.go): Parse(src, jsx, typed) returns a File, and the resolver
// reads nothing else of the source. A parser that replaces this one fills the
// same fields and keeps these promises:
//
//   - Lines count from 1. Def.Kind is "function", "method", "class" or
//     "constant"; a "method" has its class or object in Owner, and that
//     definition spans it.
//   - Ref.Def is the innermost definition around the use, -1 at module level.
//     Ref.Bind is what a bare name is, or what the receiver of a member is;
//     for Field and Typed, Bind.Type is the class as written.
//   - Exports keys are the exported names, with "default" for the default
//     export and "=" for "module.exports =" and "export =".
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
)

// Binding is the declaration behind a name.
type Binding struct {
	Kind BindKind
	// Made is, 1-based, the File.Exprs a variable was set from (Local), or that
	// it was destructured from (Loose).
	Made int32  // beside Kind, so that a use grows by nothing
	Def  int    // Defined: index into File.Defs. Local, Loose: 1 + index into File.Built, 0 for none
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

// Stored is a function, or what may be one, put under a property name: a key of
// an object, or an export of an object. The name is another name of it.
type Stored struct {
	Name string
	Ref  int // index into File.Refs; -1: Exports[Name], which is no use
}

// Ref is one use of a name. A run holds one per use of a whole file, so a field
// that only one RecvKind reads is shared with another.
type Ref struct {
	Line     int
	Def      int // innermost definition holding the use, -1 at module level
	Name     string
	Call     bool // a call, a "new" or a JSX element
	Write    bool // a property that is assigned to, not read
	Super    bool
	RecvKind RecvKind
	Bind     Binding // Bare: what Name is; Named, Field, Typed: what the receiver is
	Via      string  // Named: the middle name of x.Via.Name; This: the enclosing class or object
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
	// Built holds one entry per variable of the module, or default export, that
	// no definition holds and whose call may run code of the project: the
	// modules its value takes names from, nil when it may whatever they are.
	Built [][]string
	// See returned.go. Returns is by definition, into Objects.
	Exprs    []Expr
	Objects  []Object
	Returns  map[int]int
	Provides []Provide
	// Incomplete: text was not read, so anything above may be missing.
	Incomplete bool
}
