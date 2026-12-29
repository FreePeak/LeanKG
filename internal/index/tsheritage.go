package index

// Named is what from means by the export name of the module spec, or by a
// member of it: rest are the names after it, "a.B". The name "*" is the module
// itself. external says that spec is a package outside the project; qn is ""
// when the resolver cannot tell which element of the project it is.
func (s *TSScan) Named(from, spec, name string, rest []string) (qn string, external bool) {
	m := s.p.module(from)
	if m == nil {
		return "", false
	}
	target, internal := s.p.resolve(from, spec)
	if target == nil {
		return "", !internal
	}
	v := tsValue{mod: target, def: -1}
	if name != "*" && name != "=" {
		v = s.p.export(target, typeSpace+name, 0)
	} else if eq, ok := target.file.Exports["="]; ok {
		v = s.p.value(target, eq, 0)
	}
	for _, next := range rest {
		if !v.isModule() {
			return "", false
		}
		v = s.p.export(v.mod, typeSpace+next, 0)
	}
	if v.isModule() {
		return "", false
	}
	return v.target(), false
}
