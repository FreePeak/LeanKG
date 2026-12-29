package core

import (
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/FreePeak/LeanKG/internal/store"
)

// A type the index does not hold gives its methods to what embeds it, and no
// listing reads them. Such a type lowers an implementers answer only when it
// may give a method that a type would need to join that answer.

// outsideMethods is the method names of the standard library types most often
// embedded, by "path.Name". One that is not here may have any method.
var outsideMethods = map[string][]string{
	"sync.Mutex":     {"Lock", "TryLock", "Unlock"},
	"sync.RWMutex":   {"Lock", "RLock", "RLocker", "RUnlock", "TryLock", "TryRLock", "Unlock"},
	"sync.WaitGroup": {"Add", "Done", "Go", "Wait"},
	"sync.Once":      {"Do"},
	"sync.Locker":    {"Lock", "Unlock"},
	"sync.Pool":      {"Get", "Put"},
	"sync.Map": {"Clear", "CompareAndDelete", "CompareAndSwap", "Delete", "Load", "LoadAndDelete", "LoadOrStore",
		"Range", "Store", "Swap"},
	"bytes.Buffer": {"Available", "AvailableBuffer", "Bytes", "Cap", "Grow", "Len", "Next", "Peek", "Read", "ReadByte",
		"ReadBytes", "ReadFrom", "ReadRune", "ReadString", "Reset", "String", "Truncate", "UnreadByte", "UnreadRune",
		"Write", "WriteByte", "WriteRune", "WriteString", "WriteTo"},
	"strings.Builder": {"Cap", "Grow", "Len", "Reset", "String", "Write", "WriteByte", "WriteRune", "WriteString"},
	"bufio.Reader": {"Buffered", "Discard", "Peek", "Read", "ReadByte", "ReadBytes", "ReadLine", "ReadRune", "ReadSlice",
		"ReadString", "Reset", "Size", "UnreadByte", "UnreadRune", "WriteTo"},
	"bufio.Writer": {"Available", "AvailableBuffer", "Buffered", "Flush", "ReadFrom", "Reset", "Size", "Write", "WriteByte",
		"WriteRune", "WriteString"},
	"io.ReaderAt":             {"ReadAt"},
	"io.SectionReader":        {"Outer", "Read", "ReadAt", "Seek", "Size"},
	"io/fs.FS":                {"Open"},
	"context.Context":         {"Deadline", "Done", "Err", "Value"},
	"io.Reader":               {"Read"},
	"io.Writer":               {"Write"},
	"io.Closer":               {"Close"},
	"io.ReadWriter":           {"Read", "Write"},
	"io.ReadCloser":           {"Close", "Read"},
	"io.WriteCloser":          {"Close", "Write"},
	"io.ReadWriteCloser":      {"Close", "Read", "Write"},
	"net.Conn":                {"Close", "LocalAddr", "Read", "RemoteAddr", "SetDeadline", "SetReadDeadline", "SetWriteDeadline", "Write"},
	"net.Listener":            {"Accept", "Addr", "Close"},
	"net/http.Handler":        {"ServeHTTP"},
	"net/http.Flusher":        {"Flush"},
	"net/http.ResponseWriter": {"Header", "Write", "WriteHeader"},
}

// mayGive reports that one of the outside types embeds may have the method name.
func mayGive(embeds []string, name string) bool {
	return slices.ContainsFunc(embeds, func(t string) bool {
		known, ok := outsideMethods[t]
		return !ok || slices.Contains(known, name)
	})
}

// outsideSource is a type that has methods of types from outside the index.
type outsideSource struct {
	embeds []string // those types, as "path.Name", sorted
	// iface is set for all but a struct: an interface, an alias or a definition
	// is no implementer by itself, and gives its methods to what embeds it.
	iface bool
}

// outsideGaps is the types that are not listed and may implement the method set
// through a type from outside the index: each as "dir::Name (path.Name)". keys
// is the methods of set and holders what the project gives of each.
func (g *goSet) outsideGaps(types []store.Element, keys []string, set goMethodSet, holders []map[string]*promoted,
	listed map[string]bool,
) []string {
	// Only a method that a signature lets an outside type have can come from one.
	open := func(embeds []string) bool {
		return slices.ContainsFunc(keys, func(key string) bool {
			return methodName(key) == key && !set.methods[key].local && mayGive(embeds, key)
		})
	}
	reach := g.outsideSources(types)
	maps.DeleteFunc(reach, func(_ string, s *outsideSource) bool { return !open(s.embeds) })
	// What embeds a source, or is defined from one, has its methods too.
	queue := slices.Sorted(maps.Keys(reach))
	for i := 0; i < len(queue) && g.err == nil; i++ {
		k := queue[i]
		from := reach[k]
		up := slices.Clone(g.embedders(k, from.iface))
		for _, d := range g.definedFrom(k) {
			up = append(up, goEmbedder{key: d, iface: from.iface})
		}
		for _, t := range up {
			have := reach[t.key]
			if have == nil {
				have = &outsideSource{iface: t.iface}
				reach[t.key] = have
			}
			n := len(have.embeds)
			all := slices.Concat(have.embeds, from.embeds)
			slices.Sort(all)
			if have.embeds = slices.Compact(all); len(have.embeds) > n {
				queue = append(queue, t.key)
			}
		}
	}
	var out []string
	for _, k := range slices.Sorted(maps.Keys(reach)) {
		if s := reach[k]; !s.iface && !listed[k] && g.mayHaveAll(k, s.embeds, keys, set, holders) {
			out = append(out, strings.Replace(k, " ", "::", 1)+" ("+strings.Join(s.embeds, ", ")+")")
		}
	}
	return out
}

// mayHaveAll reports that the type of k may have every method of keys, from the
// project as holders say or from the outside types embeds.
func (g *goSet) mayHaveAll(k string, embeds, keys []string, set goMethodSet, holders []map[string]*promoted) bool {
	for i, key := range keys {
		name, want := methodName(key), set.methods[key]
		switch p := holders[i][k]; {
		case p != nil:
			// A declared method hides one of its name that is embedded; a
			// promoted one does unless an outside type gives it from higher up.
			if (p.depth == 0 || !mayGive(embeds, name)) && g.fit(p, key, want) < 0 {
				return false
			}
		case g.fields[k][name] || want.local || name != key || !mayGive(embeds, name):
			return false
		}
	}
	return true
}

// fit compares the best declaration of p with want, as goSig.compare does.
func (g *goSet) fit(p *promoted, key string, want goSig) int {
	// What comes from the predeclared error is Error() string.
	best := -1
	if len(p.decls) == 0 {
		best = want.compare(goSig{text: "()(string,)"})
	}
	for _, m := range p.decls {
		sig, ok := g.methodSig(m, key)
		if !ok {
			best = max(best, 0)
			continue
		}
		best = max(best, want.compare(sig))
	}
	return best
}

// qualifiedEmbed is a line that may embed a type of another package, and
// qualifiedName a declaration that may be an alias or a definition of one.
var (
	qualifiedEmbed = regexp.MustCompile(`(?m)(^|[{;])\s*\*?[\pL_][\pL\pN_]*\.[\pL_][\pL\pN_]*(\[[^\]]*\])?[ \t]*($|[;}]|//|\x60|")`)
	qualifiedName  = regexp.MustCompile(`^(?:type[ \t]+)?[\pL_][\pL\pN_]*(?:\[[^\]]*\])?[ \t]*=?[ \t]*\*?[\pL_][\pL\pN_]*\.[\pL_]`)
)

// outsideSources is, by "unit name", the types of types that embed a type the
// index does not hold, or are an alias or a definition of one. No reference
// names such a type, so every type is read. It records the fields of those
// structs, which hide what they embed.
func (g *goSet) outsideSources(types []store.Element) map[string]*outsideSource {
	out := map[string]*outsideSource{}
	for _, el := range types {
		if isTestdata(el.FilePath) || !qualifiedEmbed.MatchString(el.Content) && !qualifiedName.MatchString(el.Content) {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), "", "package p\n"+el.Content, parser.SkipObjectResolution)
		if err != nil {
			f, err = parser.ParseFile(token.NewFileSet(), "", "package p\ntype (\n"+el.Content+"\n)", parser.SkipObjectResolution)
		}
		if err != nil {
			continue
		}
		ts := typeSpecNamed(f, el.Name)
		if ts == nil {
			continue
		}
		key := g.unit(el.FilePath) + " " + el.Name
		s := &outsideSource{iface: true}
		var embedded []ast.Expr
		switch t := ts.Type.(type) {
		case *ast.StructType:
			s.iface, embedded = false, embeddedFields(t)
		case *ast.InterfaceType:
			for _, m := range t.Methods.List {
				if len(m.Names) == 0 {
					embedded = append(embedded, bareEmbed(m.Type))
				}
			}
		default:
			embedded = []ast.Expr{bareEmbed(t)}
		}
		for _, x := range embedded {
			if name := g.outsideName(x, el.FilePath); name != "" {
				s.embeds = append(s.embeds, name)
			}
		}
		if len(s.embeds) == 0 {
			continue
		}
		if st, ok := ts.Type.(*ast.StructType); ok {
			g.fields[key] = fieldNames(st)
		}
		if have := out[key]; have != nil { // the declaration of another build
			s.embeds = append(s.embeds, have.embeds...)
		}
		slices.Sort(s.embeds)
		s.embeds = slices.Compact(s.embeds)
		out[key] = s
	}
	return out
}

// outsideName is "path.Name" when x, written in file, names a type of a package
// outside the index, and "" for any other.
func (g *goSet) outsideName(x ast.Expr, file string) string {
	sel, ok := x.(*ast.SelectorExpr)
	if !ok {
		return ""
	}
	pkg, ok := sel.X.(*ast.Ident)
	if !ok {
		return ""
	}
	p, ok := g.importPath(file, pkg.Name)
	switch {
	case !ok: // a package named otherwise than its directory: it may give anything
		return pkg.Name + "." + sel.Sel.Name
	case p == "C": // a C type has no method
		return ""
	}
	if _, in := g.importDir(file, p); in {
		return ""
	}
	return p + "." + sel.Sel.Name
}
