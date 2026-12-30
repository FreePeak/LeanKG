package index

import "slices"

// tsStars indexes the `export *` of one barrel file by name, so that a lookup
// asks the files that can answer it and not every file the barrel exports. A
// star is named by its position in the file's Stars.
type tsStars struct {
	// walk is the stars to ask about any name: their file has stars or an
	// "export =" of its own.
	walk []int
	// named is the other stars whose file declares a name.
	named map[string][]int
	// Of the stars a name does not ask: lost says that one is of the project
	// and was not found, incomplete counts the files not read to their end.
	lost       bool
	incomplete int
}

// starsToAsk is the stars of m that a lookup of name has to ask, in their order,
// and whether one of those left out leaves the answer open.
func (p *tsProject) starsToAsk(m *tsModule, name string, depth int) (ask []int, open bool) {
	// At the end of the chain every file found answers that it cannot be seen
	// into, whatever it declares.
	if depth >= tsMaxFollows {
		ask = make([]int, len(m.file.Stars))
		for i := range ask {
			ask[i] = i
		}
		return ask, false
	}
	t := p.starsOf(m)
	named := t.named[name]
	left := t.incomplete
	for _, i := range named {
		if left == 0 {
			break
		}
		if target, _ := p.resolve(m.rel, m.file.Stars[i]); target.file.Incomplete {
			left--
		}
	}
	open = t.lost || left > 0
	switch {
	case len(t.walk) == 0:
		return named, open
	case len(named) == 0:
		return t.walk, open
	}
	ask = slices.Concat(t.walk, named)
	slices.Sort(ask)
	return ask, open
}

func (p *tsProject) starsOf(m *tsModule) *tsStars {
	if t := p.stars[m]; t != nil {
		return t
	}
	t := &tsStars{named: map[string][]int{}}
	for i, spec := range m.file.Stars {
		target, internal := p.resolve(m.rel, spec)
		if target == nil {
			t.lost = t.lost || internal
			continue
		}
		f := target.file
		if _, ok := f.Exports["="]; ok || len(f.Stars) > 0 {
			t.walk = append(t.walk, i)
			continue
		}
		if f.Incomplete {
			t.incomplete++
		}
		for name := range f.Exports {
			t.named[name] = append(t.named[name], i)
		}
		for name := range f.Types {
			if _, ok := f.Exports[name]; !ok {
				t.named[name] = append(t.named[name], i)
			}
		}
	}
	if p.stars == nil {
		p.stars = map[*tsModule]*tsStars{}
	}
	p.stars[m] = t
	return t
}
