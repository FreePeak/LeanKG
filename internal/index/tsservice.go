package index

// Members of the objects that a function returns or a service tag is given
// (internal/jsts/returned.go). A value set from such a function or tag resolves
// a member only when the code proves it: the call matches how the function
// gives its object, the tag is one of the "effect" library by its import, and
// every place that gives the tag an object, outside tests and mocks, names the
// same definition. Anything else stays open.

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/FreePeak/LeanKG/internal/jsts"
	"github.com/FreePeak/LeanKG/internal/store"
)

// given is what a value of the expression n of m holds as name.
func (p *tsProject) given(m *tsModule, n int32, name string, depth int) tsValue {
	if depth > tsMaxFollows || int(n) > len(m.file.Exprs) {
		return tsOpen
	}
	e := m.file.Exprs[n-1]
	v := p.expr(m, e, depth+1)
	if !v.isDef() {
		return tsOpen
	}
	o, ok := v.mod.returned(v.def)
	if !ok || !had(o.Mode, e) {
		return tsOpen
	}
	return p.objectMember(v.mod, o, name, depth+1)
}

// expr is the value of the name chain of e in m.
func (p *tsProject) expr(m *tsModule, e jsts.Expr, depth int) tsValue {
	v := p.value(m, e.Root, depth+1)
	for _, seg := range e.Path {
		v = p.member(v, seg, depth+1)
	}
	return v
}

// had reports that e gets the object of a function of mode.
func had(mode jsts.Mode, e jsts.Expr) bool {
	switch mode {
	case jsts.ModeCall:
		return e.Called && !e.Yielded
	case jsts.ModeAwait:
		return e.Called && e.Awaited
	case jsts.ModeYieldCall:
		return e.Called && e.Yielded
	}
	return !e.Called && e.Yielded
}

// returned is the object that the definition def of m gives.
func (m *tsModule) returned(def int) (jsts.Object, bool) {
	i, ok := m.file.Returns[def]
	if !ok {
		return jsts.Object{}, false
	}
	return m.file.Objects[i], true
}

// objectMember is name of the object o written in m.
func (p *tsProject) objectMember(m *tsModule, o jsts.Object, name string, depth int) tsValue {
	i := slices.IndexFunc(o.Members, func(x jsts.Member) bool { return x.Name == name })
	if i < 0 || depth > tsMaxFollows {
		return tsOpen
	}
	for _, of := range o.Of {
		if v := p.expr(m, m.file.Exprs[of-1], depth+1); !v.isDef() || !v.mod.file.Defs[v.def].Tag {
			return tsOpen
		}
	}
	if x := o.Members[i]; x.Def >= 0 {
		if x.Def < len(m.qns) {
			return tsValue{mod: m, def: x.Def}
		}
	} else if v := p.expr(m, m.file.Exprs[x.Alias-1], depth+1); v.isDef() {
		return v
	}
	return tsOpen
}

// shapes writes what another file takes from the objects of m.
func (m *tsModule) shapes(b *strings.Builder) {
	f := m.file
	expr := func(n int) {
		if n == 0 {
			return
		}
		e := f.Exprs[n-1]
		if e.Root.Kind == jsts.Defined {
			e.Root.Name, e.Root.Def = m.definition(e.Root.Def), 0
		}
		fmt.Fprint(b, " ", e)
	}
	object := func(o jsts.Object) {
		fmt.Fprint(b, " ", o.Mode)
		for _, n := range o.Of {
			expr(n)
		}
		for _, x := range o.Members {
			fmt.Fprint(b, " ", x.Name, " ")
			if x.Def >= 0 {
				b.WriteString(m.definition(x.Def))
			}
			expr(x.Alias)
		}
		fmt.Fprintln(b)
	}
	for _, d := range slices.Sorted(maps.Keys(f.Returns)) {
		fmt.Fprint(b, "returns ", m.definition(d))
		object(f.Objects[f.Returns[d]])
	}
	for _, pr := range f.Provides {
		b.WriteString("provides")
		expr(pr.Tag)
		expr(pr.Value)
		if pr.Object >= 0 {
			object(f.Objects[pr.Object])
		}
		fmt.Fprintln(b)
	}
}

// returnedEdges adds, from each function to the functions written in the object
// it gives: it hands them on, as "{ save }" hands on a function of its own.
func (m *tsModule) returnedEdges(set *edgeSet) {
	for _, d := range slices.Sorted(maps.Keys(m.file.Returns)) {
		for _, x := range m.file.Objects[m.file.Returns[d]].Members {
			if d < len(m.qns) && x.Def >= 0 && x.Def < len(m.qns) {
				set.addAt(store.Relationship{Source: m.qns[d], Target: m.qns[x.Def], RelType: "references", Confidence: tsConf}, m.file.Defs[x.Def].Start)
			}
		}
	}
}
