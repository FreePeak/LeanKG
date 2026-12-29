package jsts

import (
	"maps"
	"slices"
	"strings"
)

// linkTwins makes one symbol of a type and a value that one scope declares under
// one name: who asks for the name asks for the uses of both.
func (p *parser) linkTwins() {
	module := p.module()
	scopes := slices.SortedFunc(maps.Keys(p.scopes), func(a, b span) int { return a.from - b.from })
	for _, s := range scopes {
		if s != module && !p.namespaces[s.from] {
			continue
		}
		names := p.scopes[s]
		for _, key := range slices.Sorted(maps.Keys(names)) {
			name, isType := strings.CutPrefix(key, typeKey(""))
			t := names[key]
			v, ok := names[name]
			if !isType || !ok || t.Kind != Declared {
				continue
			}
			sym := &p.f.Symbols[t.Def]
			switch {
			case v.Kind == Defined:
				sym.Def = int32(v.Def + 1)
			case v.Kind != Local && v.Kind != Loose:
				continue
			case v.Def > 0 && p.f.Values[v.Def-1].Sym > 0:
				if twin := p.f.Values[v.Def-1].Sym; int(twin) != t.Def+1 {
					sym.Twin = twin
				}
			case v.Def > 0:
				p.f.Values[v.Def-1].Sym = int32(t.Def + 1)
			default:
				p.f.Values = append(p.f.Values, Value{Sym: int32(t.Def + 1)})
				v.Def = len(p.f.Values)
				names[name] = v
			}
			sym.Both, sym.Member = true, s != module
		}
	}
}
