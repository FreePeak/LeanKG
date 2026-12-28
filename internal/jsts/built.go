package jsts

import (
	"slices"
	"strings"
)

// A variable of the module that no definition holds may still run code of the
// project when it is called: "const load = wrap(function* () {…})". Which ones
// may is told here, once every name of the file is declared.

// unheld is such a variable, or a default export, and the tokens of its value.
type unheld struct {
	name, export string // export: the key of File.Exports that holds a value without a name
	from, to     int    // to < from: it has no value
	constant     bool   // a const, so never given another value
	sym          int    // 1-based into File.Symbols: the constant it declares, 0 for none
}

// declaredUnheld records the variables of one declarator: name, or the names of
// the pattern at pattern, and returns them. Their value is the tokens from to to.
func (p *parser) declaredUnheld(pattern int, name string, from, to int, constant bool) (names []string) {
	if pattern < 0 {
		names = []string{name}
	} else {
		for k := pattern + 1; k < p.end(pattern); k++ {
			if p.ident(k) && !p.is(k+1, ":") {
				names = append(names, p.t[k].text)
			}
		}
	}
	for _, n := range names {
		p.unheld = append(p.unheld, unheld{name: n, from: from, to: to, constant: constant})
	}
	return names
}

// unnamed records a function, class or arrow that is exported without a name,
// from token k: no definition holds it.
func (p *parser) unnamed(as string, k int) {
	p.f.Exports[as] = Binding{Kind: Local}
	p.unheld = append(p.unheld, unheld{export: as, from: k, to: p.exprEnd(k), constant: true})
}

// markBuilt sets Def, and File.Values, of each variable and export whose call may
// run code of the project or that a symbol declares.
func (p *parser) markBuilt() {
	var again map[string]bool     // names that are given a value after they are declared
	literals := map[string]bool{} // the constants of the module that are one literal
	for _, v := range p.unheld {
		if v.constant && v.from == v.to && p.t[v.from].kind != tIdent {
			literals[v.name] = true
		}
	}
	for _, v := range p.unheld {
		scope, key := p.scopes[p.module()], v.name
		if v.export != "" {
			scope, key = p.f.Exports, v.export
		}
		b := scope[key]
		if b.Kind != Local && b.Kind != Loose {
			continue
		}
		fixed := v.constant
		if !fixed && v.to >= v.from {
			if again == nil {
				again = p.assigned()
			}
			fixed = !again[v.name]
		}
		specs, outside := p.outside(v.from, v.to, literals)
		value := Value{Runs: true}
		switch {
		case !fixed || !outside:
		case len(specs) == 0:
			value.Runs = false
		default:
			slices.Sort(specs)
			value.Specs = slices.Compact(specs)
		}
		// A variable that is given a value again is not the one it was built as.
		if v.sym > 0 && fixed {
			value.Sym = int32(v.sym)
		} else if v.sym > 0 {
			p.f.Symbols[v.sym-1].Kind = ""
		}
		if !value.Runs && value.Sym == 0 {
			continue
		}
		p.f.Values = append(p.f.Values, value)
		b.Def = len(p.f.Values)
		scope[key] = b
	}
}

// assigned is the names that an assignment gives a value.
func (p *parser) assigned() map[string]bool {
	out := map[string]bool{}
	for k := 0; k+1 < len(p.t); k++ {
		switch p.t[k+1].text {
		case "=", "||=", "&&=", "??=":
			if p.ident(k) && !p.skip[k] && !p.is(k-1, ".") && !p.is(k-1, "?.") {
				out[p.t[k].text] = true
			}
		}
	}
	return out
}

// outside reports that the value from token i to end is made of packages and
// globals alone, so that a call of it stays outside the project: it names no
// declaration of this file but a parameter or a local of its own, and calls
// nothing of one. specs is the modules it takes names from.
func (p *parser) outside(i, end int, literals map[string]bool) (specs []string, ok bool) {
	for k := i; k <= end && k < len(p.t); k++ {
		if !p.ident(k) || p.skip[k] || p.is(k-1, ".") || p.is(k-1, "?.") {
			continue
		}
		name := p.t[k].text
		switch {
		case name == "require" || name == "import":
			if !p.is(k+1, "(") || k+2 >= len(p.t) || p.t[k+2].kind != tString {
				return nil, false
			}
			specs = append(specs, strings.Clone(p.t[k+2].text))
			continue
		case reserved[name], p.is(k+1, ":") && (p.is(k-1, "{") || p.is(k-1, ",")): // a key
			continue
		}
		b, found := p.visible(k, name)
		switch {
		case !found: // a global
		case b.Kind == Imported:
			specs = append(specs, strings.Clone(b.Spec))
		case b != p.scopes[p.module()][name]: // of the value's own
			j := k
			for p.is(j+1, ".") || p.is(j+1, "?.") {
				j += 2
			}
			if p.is(j+1, "(") {
				return nil, false
			}
		case !literals[name]:
			return nil, false
		}
	}
	return specs, true
}
