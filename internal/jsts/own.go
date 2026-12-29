package jsts

import "strings"

// own copies the strings f keeps. They are slices of the source, so a resolver
// that holds many files would otherwise hold the whole of each.
func (f *File) own() {
	seen := map[string]string{}
	str := func(s *string) {
		v, ok := seen[*s]
		if !ok {
			v = strings.Clone(*s)
			seen[v] = v
		}
		*s = v
	}
	binding := func(b Binding) Binding {
		str(&b.Spec)
		str(&b.Name)
		str(&b.Type)
		return b
	}
	for i := range f.Defs {
		str(&f.Defs[i].Name)
		str(&f.Defs[i].Owner)
	}
	for i := range f.Refs {
		r := &f.Refs[i]
		str(&r.Name)
		str(&r.Via)
		r.Bind = binding(r.Bind)
	}
	for i := range f.Stored {
		str(&f.Stored[i].Name)
	}
	for i := range f.Handed {
		str(&f.Handed[i].Prop)
	}
	for i := range f.Decorated {
		str(&f.Decorated[i].Name)
	}
	for i := range f.Stars {
		str(&f.Stars[i])
	}
	exports := make(map[string]Binding, len(f.Exports))
	for name, b := range f.Exports {
		str(&name)
		exports[name] = binding(b)
	}
	extends := make(map[string]Binding, len(f.Extends))
	for name, b := range f.Extends {
		str(&name)
		extends[name] = binding(b)
	}
	f.Exports, f.Extends = exports, extends
	for i := range f.Exprs {
		f.Exprs[i].Root = binding(f.Exprs[i].Root)
		for j := range f.Exprs[i].Path {
			str(&f.Exprs[i].Path[j])
		}
	}
	for i := range f.Objects {
		for j := range f.Objects[i].Members {
			str(&f.Objects[i].Members[j].Name)
		}
	}
	for i := range f.Symbols {
		str(&f.Symbols[i].Name)
		for j := range f.Symbols[i].Bases {
			f.Symbols[i].Bases[j] = binding(f.Symbols[i].Bases[j])
		}
	}
	var types map[string]Binding
	for name, b := range f.Types {
		str(&name)
		if types == nil {
			types = map[string]Binding{}
		}
		types[name] = binding(b)
	}
	f.Types = types
	var instances map[string]Binding
	for name, b := range f.Instances {
		str(&name)
		if instances == nil {
			instances = map[string]Binding{}
		}
		instances[name] = binding(b)
	}
	f.Instances = instances
	var implements map[string][]Binding
	for name, list := range f.Implements {
		str(&name)
		for i := range list {
			list[i] = binding(list[i])
		}
		if implements == nil {
			implements = map[string][]Binding{}
		}
		implements[name] = list
	}
	f.Implements = implements
}
