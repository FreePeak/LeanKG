package index

// Members of the objects that a function returns or a service tag is given
// (internal/jsts/returned.go). A value set from such a function or tag resolves
// a member only when the code proves it: the call matches how the function
// gives its object, the tag is one of the "effect" library by its import, and
// every place that gives the tag an object, outside tests and mocks, names the
// same definition. Anything else stays open.

import (
	"bytes"
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/FreePeak/LeanKG/internal/jsts"
	"github.com/FreePeak/LeanKG/internal/store"
)

const tsServiceKVKey = "ts_services" // "file\ttag\tplace\tname\tqualified name"

// tsInstance begins, in a recorded place, the qualified name of a class that
// the member holds a variable of.
const tsInstance = "\x1f"

// tsReplaced is, as a recorded place, one that replaces the named member alone,
// with what is not read.
const tsReplaced = "?"

// given is what a value of the expression n of m holds as name.
func (p *tsProject) given(m *tsModule, n int32, name string, depth int) tsValue {
	if depth > tsMaxFollows || int(n) > len(m.file.Exprs) {
		return tsOpen
	}
	e := m.file.Exprs[n-1]
	v := p.expr(m, e, depth+1)
	if !v.isDef() || slices.Contains(e.Written, name) {
		return tsOpen
	}
	if v.mod.file.Defs[v.def].Tag {
		if !e.Yielded || e.Called {
			return tsOpen
		}
		return p.service(v.qn(), name)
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
	if !p.tagsAround(m, o, depth) {
		return tsOpen
	}
	if x := o.Members[i]; x.Def >= 0 {
		if x.Def < len(m.qns) {
			return tsValue{mod: m, def: x.Def}
		}
	} else {
		e := m.file.Exprs[x.Alias-1]
		if v := p.expr(m, e, depth+1); v.isDef() {
			// The name of a variable of a class gives its type here.
			v.instance = v.instance || len(e.Path) == 0 && e.Root.Type != ""
			return v
		}
	}
	return tsOpen
}

// tsOfKey is the "X.of" chains of one object, checked at one depth.
type tsOfKey struct {
	of    *int
	depth int
}

// tagsAround reports that every "X.of" around o names a tag. An object has one per
// return, and each may lead back through another such object, so one lookup
// checks an object once at each depth.
func (p *tsProject) tagsAround(m *tsModule, o jsts.Object, depth int) bool {
	if len(o.Of) == 0 {
		return true
	}
	k := tsOfKey{&o.Of[0], depth}
	if ok, done := p.ofTags[k]; done {
		return ok
	}
	if p.ofTags == nil {
		p.ofTags = map[tsOfKey]bool{}
		defer func() { p.ofTags = nil }()
	}
	all := !slices.ContainsFunc(o.Of, func(of int) bool {
		p.ofChecks++
		v := p.expr(m, m.file.Exprs[of-1], depth+1)
		return !v.isDef() || !v.mod.file.Defs[v.def].Tag
	})
	p.ofTags[k] = all
	return all
}

// service is name of the object the tag of qn is given.
func (p *tsProject) service(tag, name string) tsValue {
	if p.services == nil {
		p.collectServices()
	}
	to, instance := strings.CutPrefix(p.services[tag][name], tsInstance)
	rel, _, _ := strings.Cut(to, "::")
	if m := p.module(rel); to != "" && m != nil {
		if i := slices.Index(m.qns, to); i >= 0 {
			return tsValue{mod: m, def: i, instance: instance}
		}
	}
	return tsOpen
}

// tsStandIn reports a test or a mock: what it gives a tag is not what the
// project runs. The tests are those of search and scope (store.TestPaths); the
// mocks and fakes beside the source, which those do not count, are added here.
// Folders are told in any case, and at the root as below it.
func tsStandIn(rel string) bool {
	s := "/" + strings.ToLower(rel)
	return !store.TestPaths.Admits(store.Element{FilePath: s}) ||
		slices.ContainsFunc([]string{"/__mocks__/", "/mocks/", ".mock.", "/mock.", "/fake."},
			func(part string) bool { return strings.Contains(s, part) })
}

// tsGiving is what a file that gives a tag an object spells: a Layer
// constructor, "X.of", the options of an "Effect.Service" class,
// "provideService" or a context made with the tag.
var tsGiving = [][]byte{[]byte("Layer"), []byte(".of("), []byte("Effect.Service"), []byte("provideService"),
	[]byte("Context.make"), []byte("Context.add"), []byte("effect/Context"), []byte("Context as")}

// gives reports that src may give a tag an object.
func gives(src []byte) bool {
	return slices.ContainsFunc(tsGiving, func(word []byte) bool { return bytes.Contains(src, word) })
}

// collectServices reads every place that gives a tag an object. Only a file
// that spells one is parsed.
func (p *tsProject) collectServices() {
	p.services, p.places = map[string]map[string]string{}, map[string][]string{} // a tag asked for meanwhile is open
	if !p.tagged {
		return
	}
	var lines []string
	for _, rel := range slices.Sorted(maps.Keys(p.files)) {
		p.places[rel] = nil
		if tsStandIn(rel) {
			continue
		}
		// A file that is parsed already is not read again.
		m := p.mods[rel]
		if m == nil {
			if src, ok := p.read(rel); ok && gives(src) {
				m = p.module(rel)
			}
		}
		if m == nil || !m.gives {
			continue
		}
		for n, pr := range m.file.Provides {
			tag := p.expr(m, m.file.Exprs[pr.Tag-1], 0)
			if !tag.isDef() || !tag.mod.file.Defs[tag.def].Tag || pr.Value > 0 && p.echoes(m, pr.Value, tag.qn()) {
				continue
			}
			place := tag.qn() + "\t" + rel + ":" + strconv.Itoa(n) + "\t"
			if pr.Replaces != nil {
				for _, name := range pr.Replaces {
					p.places[rel] = append(p.places[rel], place+name+"\t"+tsReplaced)
				}
				continue
			}
			members, seen := p.provided(m, pr)
			if !seen {
				p.places[rel] = append(p.places[rel], place+"*\t")
				continue
			}
			p.places[rel] = append(p.places[rel], place+"\t")
			for name, to := range members {
				p.places[rel] = append(p.places[rel], place+name+"\t"+to)
			}
		}
		slices.Sort(p.places[rel])
		for _, l := range p.places[rel] {
			lines = append(lines, rel+"\t"+l)
		}
	}
	p.services = combine(lines)
}

// echoes reports that the value of the expression n of m is what "yield*" got
// from tag itself: given to tag again, it gives it nothing new.
func (p *tsProject) echoes(m *tsModule, n int, tag string) bool {
	e := m.file.Exprs[n-1]
	v := p.expr(m, e, 0)
	if v.isMade() {
		m, e = v.mod, v.mod.file.Exprs[v.made-1]
		v = p.expr(m, e, 0)
	}
	return e.Yielded && !e.Called && v.isDef() && v.qn() == tag
}

// provided is the members of what pr gives its tag, seen false when it cannot
// be looked into.
func (p *tsProject) provided(m *tsModule, pr jsts.Provide) (map[string]string, bool) {
	out := map[string]string{}
	all := func(from *tsModule, o jsts.Object) {
		for _, x := range o.Members {
			switch v := p.objectMember(from, o, x.Name, 0); {
			case v.isDef() && v.instance:
				out[x.Name] = tsInstance + v.qn()
			case v.isDef():
				out[x.Name] = v.qn()
			}
		}
	}
	if pr.Object >= 0 {
		all(m, m.file.Objects[pr.Object])
		return out, true
	}
	if pr.Value == 0 {
		return nil, false
	}
	e := m.file.Exprs[pr.Value-1]
	v := p.expr(m, e, 0)
	if !v.isDef() {
		return nil, false
	}
	if o, ok := v.mod.returned(v.def); ok && had(o.Mode, e) {
		all(v.mod, o)
		return out, true
	}
	if d := v.mod.file.Defs[v.def]; d.Kind == "constant" && !d.Tag && !e.Called && !e.Yielded {
		for k, i := range v.mod.members {
			if k.owner == d.Name && k.at == v.def && i < len(v.mod.qns) && !v.mod.file.Defs[i].Replaced {
				out[k.name] = v.mod.qns[i]
			}
		}
		return out, true
	}
	return nil, false
}

// combine is tag -> name -> the definition that every place of the tag gives,
// from the recorded lines.
func combine(lines []string) map[string]map[string]string {
	places := map[string]map[string]bool{}
	given := map[string]map[string]map[string]string{} // tag, name, place
	replaced := map[string]bool{}                      // "tag\tname"
	for _, line := range lines {
		f := strings.Split(line, "\t")
		if len(f) != 5 {
			continue
		}
		tag, place, name, to := f[1], f[2], f[3], f[4]
		if to == tsReplaced { // no place of the tag: it says nothing of the rest
			replaced[tag+"\t"+name] = true
			continue
		}
		if places[tag] == nil {
			places[tag], given[tag] = map[string]bool{}, map[string]map[string]string{}
		}
		places[tag][place] = true
		if name == "" || name == "*" {
			continue
		}
		if given[tag][name] == nil {
			given[tag][name] = map[string]string{}
		}
		given[tag][name][place] = to
	}
	out := map[string]map[string]string{}
	for tag, names := range given {
		out[tag] = map[string]string{}
		for name, by := range names {
			targets := map[string]bool{}
			for _, to := range by {
				targets[to] = true
			}
			if len(by) == len(places[tag]) && len(targets) == 1 && !replaced[tag+"\t"+name] {
				for to := range targets {
					out[tag][name] = to
				}
			}
		}
	}
	return out
}

// serviceState is the recorded places of a project's tags.
func serviceState(ctx context.Context, kv store.KV) (map[string]map[string]string, error) {
	recorded, _, err := kv.KVGet(ctx, rootKVNamespace, tsServiceKVKey)
	return combine(splitLines(recorded)), err
}

// Services loads what the index recorded of the project's service tags, so the
// scan resolves their members as the index did.
func (s *TSScan) Services(ctx context.Context, kv store.KV) (err error) {
	s.p.services, err = serviceState(ctx, kv)
	return err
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
	// What an exported variable was set from, and which members it lost.
	for _, name := range slices.Sorted(maps.Keys(f.Exports)) {
		if n := f.Exports[name].Made; n > 0 {
			fmt.Fprint(b, "made ", name)
			expr(int(n))
			fmt.Fprintln(b)
		}
	}
	for _, d := range slices.Sorted(maps.Keys(f.Returns)) {
		fmt.Fprint(b, "returns ", m.definition(d))
		object(f.Objects[f.Returns[d]])
	}
	for _, pr := range f.Provides {
		b.WriteString("provides")
		expr(pr.Tag)
		expr(pr.Value)
		fmt.Fprint(b, pr.Replaces)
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
	// A layer hands on what it gives its tag, as the function around does.
	for _, pr := range m.file.Provides {
		if pr.Object < 0 {
			continue
		}
		for _, x := range m.file.Objects[pr.Object].Members {
			if x.Def < 0 || x.Def >= len(m.qns) {
				continue
			}
			if d := m.around(x.Def); d >= 0 && d < len(m.qns) {
				set.addAt(store.Relationship{Source: m.qns[d], Target: m.qns[x.Def], RelType: "references", Confidence: tsConf}, m.file.Defs[x.Def].Start)
			}
		}
	}
}

// around is the innermost definition of m that holds the definition at, -1
// without one.
func (m *tsModule) around(at int) int {
	d, best := m.file.Defs[at], -1
	for i, x := range m.file.Defs {
		// Another member of the same object is beside it, also on one line.
		sibling := d.Owner != "" && x.Owner == d.Owner
		if i != at && !sibling && !x.Returned && x.Start <= d.Start && x.End >= d.End && (best < 0 || x.Start >= m.file.Defs[best].Start) {
			best = i
		}
	}
	return best
}

// addReached adds the elements of fe that only its own rules resolve: what a
// returned or a given object holds, and a tag or maker written as a constant.
func (fe fileElements) addReached(to map[string]bool) {
	if fe.script == nil {
		return
	}
	for i, d := range fe.script.Defs {
		if i < len(fe.elements) && (d.Returned || d.Tag && d.Kind == "constant") {
			to[fe.elements[i].qn] = true
		}
	}
	for _, e := range fe.elements[len(fe.elements)-fe.nsyms:] {
		to[e.qn] = true
	}
}

// keepNames gives the elements of fe that are there without the returned
// objects the names they have without them: a function written in such an
// object is a new element and renames none, whatever it now holds.
func keepNames(rel, lang string, read []jsts.Def, defs []indexDef, fe fileElements) {
	added := func(i int) bool { return i < len(read) && read[i].Returned }
	// An added element changes the name of another only when it is around one
	// that is named by what holds it, or took its name first.
	some, renamed := false, false
	for i := range defs {
		if added(i) {
			some = true
			continue
		}
		e := fe.elements[i]
		renamed = renamed || strings.HasSuffix(e.qn, ")") || e.recv == "" && (e.etype == "method" || e.etype == "constant") && e.parent >= 0 && added(e.parent)
	}
	if !some {
		return
	}
	var names []indexedElem
	if renamed {
		var old []indexDef
		for i, d := range defs {
			if !added(i) {
				old = append(old, d)
			}
		}
		names = indexDefsToElements(rel, lang, old).elements
	}
	qns, next := make([]string, len(defs)), 0
	var order []int // the old elements first: they keep their names
	for i := range defs {
		if !added(i) {
			if qns[i] = fe.elements[i].qn; renamed {
				qns[i], next = names[next].qn, next+1
			}
			order = append(order, i)
		}
	}
	for i, d := range defs {
		if added(i) {
			qns[i] = rel + "::" + d.Name
			if d.Owner != "" {
				qns[i] = rel + "::" + d.Owner + "." + d.Name
			}
			order = append(order, i)
		}
	}
	list := make([]string, len(order))
	for k, i := range order {
		list[k] = qns[i]
	}
	for k, q := range uniqueQNs(map[string]bool{}, list) {
		fe.elements[order[k]].qn = q
	}
}

// declarationsOnly leaves a member of a returned object its comment and first
// line: its text is its maker's, and stored once.
func declarationsOnly(read []jsts.Def, fe fileElements) {
	for i, d := range read {
		if !d.Returned || d.Owner == "" || i >= len(fe.elements) {
			continue
		}
		e := &fe.elements[i]
		if k := strings.IndexByte(e.content[min(e.docLen, len(e.content)):], '\n'); k >= 0 {
			e.textAt = e.start - strings.Count(e.content[:e.docLen], "\n")
			e.content = e.content[:e.docLen+k]
		}
	}
}
