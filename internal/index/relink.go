package index

import (
	"context"
	"maps"
	"slices"
	"strings"
)

// A call edge of one directory can depend on what another declares. So that an
// incremental run links as a first index does, each directory records what it
// looked up (its uses), and each records what others can look up in it (its
// surface and declarations). A change to the latter re-links the directories
// whose uses name it, although none of their files changed.
const (
	surfaceKVNamespace = "go-surface" // directory -> "name\tqualified\ttype" lines
	usesKVNamespace    = "go-lookups" // directory -> the keys below it looked up
	relinkKVKey        = "go_relink_dirs"
	usesAll            = "*" // lookups not saved yet: any change may matter
)

// A key names one lookup across directories.
func qualKey(dir, name string) string { return "q\t" + dir + "\t" + name } // pkg.name
func typeKey(dir, name string) string { return "t\t" + dir + "\t" + name } // a type's shape, an interface's methods
func varKey(dir, name string) string  { return "v\t" + dir + "\t" + name } // a package variable's type
func funcKey(dir, name string) string { return "f\t" + dir + "\t" + name } // result types of a function
func importKey(base string) string    { return "b\t" + base }              // which directory an import is
func clauseKey(dir string) string     { return "p\t" + dir }               // the name a package is imported under

// methodKey names the lookup of one method of one type.
func methodKey(dir, owner, name string) string { return "o\t" + dir + "\t" + owner + "\t" + name }

// dispatchUse is the key of a call of method name through an interface that
// needs the methods need. capped says its candidates were over the cap, so that
// losing one can bring them under it.
func dispatchUse(name string, need []string, capped bool) string {
	kind := "m"
	if capped {
		kind = "c"
	}
	return kind + "\t" + name + "\t" + strings.Join(slices.Compact(slices.Sorted(slices.Values(need))), ",")
}

// parseDispatchUse reads a key of dispatchUse back.
func parseDispatchUse(used string) (name string, need []string, capped, ok bool) {
	f := strings.Split(used, "\t")
	if len(f) != 3 || f[0] != "m" && f[0] != "c" {
		return "", nil, false, false
	}
	if f[2] != "" {
		need = strings.Split(f[2], ",")
	}
	return f[1], need, f[0] == "c", true
}

// answersMayDiffer reports whether a lookup dir recorded (used) can answer
// differently after the run's changes.
func (cx *crossIndex) answersMayDiffer(ctx context.Context, st Store, differ changes, dir string, used []string) (bool, error) {
	for _, key := range used {
		if !differ.touches(key) {
			continue
		}
		over, err := cx.staysOverCap(ctx, st, dir, key)
		if err != nil || !over {
			return err == nil, err
		}
	}
	return false, nil
}

// staysOverCap reports that the capped dispatch key of dir is over the cap after
// the change too, whoever in dir makes the call: it linked nothing and links
// nothing. Only the implementers that every caller reaches are counted: no test
// file, no build restriction and no program of its own.
func (cx *crossIndex) staysOverCap(ctx context.Context, st Store, dir, key string) (bool, error) {
	name, need, capped, ok := parseDispatchUse(key)
	if !ok || !capped {
		return false, nil
	}
	counts, known := cx.sure[key]
	if !known {
		stored, _, err := cx.storedRefs(ctx, st, name)
		if err != nil {
			return false, err
		}
		counts = map[string]int{}
		for _, r := range slices.Concat(cx.byName[name], stored) {
			d := dirOf(r.rel)
			decls := cx.decls[d]
			if r.etype == "method" && !isTestFile(r.rel) && !decls.solo[r.rel] &&
				decls.builds[r.rel] == "" && nameTags(r.rel) == nil && cx.typeHas(r, need) {
				counts[d]++
				counts[""]++ // all of them: no directory is named ""
			}
		}
		if cx.sure == nil {
			cx.sure = map[string]map[string]int{}
		}
		cx.sure[key] = counts
	}
	n := counts[""]
	if len(cx.decls[dir].solo) > 0 {
		n -= counts[dir] // a program of its own reaches nothing beside it
	}
	return n > maxDispatchCandidates, nil
}

// methodMove is a method that interface calls may link differently after a
// change: the methods of its type before and after, and whether its own
// declaration is new or gone.
type methodMove struct {
	added, removed bool
	before, after  []string
	open           bool // the type's methods are not recorded (a program of its own)
}

// relinks reports whether m can change the links of a call that needs the
// methods need, capped when its candidates were over the cap.
func (m methodMove) relinks(need []string, capped bool) bool {
	lacks := func(have []string) bool {
		return slices.ContainsFunc(need, func(n string) bool { return !slices.Contains(have, n) })
	}
	had, has := m.open || !lacks(m.before), m.open || !lacks(m.after)
	switch {
	case m.added && m.removed: // declared anew under the same name
		return had || has
	case m.added:
		return has
	case m.removed:
		return had && capped // the link to it goes with it
	}
	return had != has
}

// changes are the lookups that can answer differently after a run's changes.
type changes struct {
	keys  map[string]bool
	moves map[string][]methodMove // by method name
}

// touches reports whether the lookup a directory recorded as used can answer
// differently.
func (c changes) touches(used string) bool {
	if used == usesAll || c.keys[used] {
		return true
	}
	name, need, capped, ok := parseDispatchUse(used)
	return ok && slices.ContainsFunc(c.moves[name], func(m methodMove) bool { return m.relinks(need, capped) })
}

// clauseLine starts a surface line that names a package clause of the
// directory; it has too few fields to be read as an element.
const clauseLine = "package\t"

// add records what may answer differently between the old and new surface and
// declaration lines of dir.
func (c changes) add(dir, oldSurface, newSurface, oldDecls, newDecls string) {
	if (oldSurface == "") != (newSurface == "") && dir != "." {
		c.keys[importKey(baseOf(dir))] = true
	}
	isClause := func(l string) bool { return strings.HasPrefix(l, clauseLine) }
	if slices.ContainsFunc(slices.Concat(linesOnlyIn(oldSurface, newSurface), linesOnlyIn(newSurface, oldSurface)), isClause) {
		c.keys[clauseKey(dir)] = true
	}
	before, after := parseDeclLines(oldDecls), parseDeclLines(newDecls)
	shapes := map[string]bool{}          // types whose lookups may all differ
	sets := map[string]bool{}            // types whose method set may differ
	moved := map[[2]string]*methodMove{} // by name and qualified name
	surface := func(lines []string, gone bool) {
		for _, line := range lines {
			f := strings.Split(line, "\t")
			if len(f) != 3 {
				continue
			}
			name, etype := f[0], f[2]
			if etype != "method" {
				// A call of pkg.name links to every declaration of it, so one
				// that goes only takes its own links with it.
				if !gone {
					c.keys[qualKey(dir, name)] = true
				}
				c.keys[typeKey(dir, name)] = true
				continue
			}
			qn, facts, _ := strings.Cut(f[1], "\x01")
			t := ownerOf(qn)
			sets[t] = true
			// One that goes can uncover another an embedded type has.
			c.keys[methodKey(dir, t, name)] = true
			if strings.Contains(facts, "solo") {
				shapes[t] = true // no record holds its methods
			}
			m := moved[[2]string{name, qn}]
			if m == nil {
				m = &methodMove{before: before.methods[t], after: after.methods[t]}
				moved[[2]string{name, qn}] = m
			}
			m.open = m.open || strings.Contains(facts, "solo")
			m.removed = m.removed || gone
			m.added = m.added || !gone
		}
	}
	surface(linesOnlyIn(oldSurface, newSurface), true)
	surface(linesOnlyIn(newSurface, oldSurface), false)
	for k, m := range moved {
		c.moves[k[0]] = append(c.moves[k[0]], *m)
	}
	for _, line := range slices.Concat(linesOnlyIn(oldDecls, newDecls), linesOnlyIn(newDecls, oldDecls)) {
		f := strings.Split(line, "\t")
		switch {
		case len(f) == 2 && f[1] == "z": // a function or field that files type differently
			owner, _, _ := strings.Cut(f[0], ".")
			c.keys[funcKey(dir, f[0])] = true
			c.keys[typeKey(dir, owner)] = true
		case isVarLine(f):
			c.keys[varKey(dir, f[0])] = true
		case len(f) == 5 && f[1] == "r":
			c.keys[funcKey(dir, f[0])] = true
		case len(f) == 3 && f[1] == "k":
			sets[f[0]] = true
			c.keys[methodKey(dir, f[0], f[2])] = true
		case len(f) > 1:
			shapes[f[0]] = true
		}
	}
	// A type that gained or lost a method may now satisfy, or stop satisfying,
	// an interface called through one of the methods it keeps. A change to an
	// interface itself shows under its type key, which every call through it used.
	for t := range shapes {
		c.keys[typeKey(dir, t)] = true
	}
	for t := range sets {
		was, is := before.methods[t], after.methods[t]
		if (len(was) == 0) != (len(is) == 0) {
			c.keys[typeKey(dir, t)] = true // it became, or stopped being, a type with methods
		}
		if slices.Equal(slices.Sorted(slices.Values(was)), slices.Sorted(slices.Values(is))) {
			continue
		}
		for _, name := range is {
			if slices.Contains(was, name) {
				c.moves[name] = append(c.moves[name], methodMove{before: was, after: is})
			}
		}
	}
}

// linesOnlyIn are the lines of a that b lacks, each as often as a has more.
func linesOnlyIn(a, b string) []string {
	if a == b {
		return nil
	}
	count := map[string]int{}
	for _, l := range splitLines(b) {
		count[l]++
	}
	var out []string
	for _, l := range splitLines(a) {
		if count[l] > 0 {
			count[l]--
			continue
		}
		out = append(out, l)
	}
	return out
}

func splitLines(v string) []string {
	if v == "" {
		return nil
	}
	return strings.Split(v, "\n")
}

func joinSorted(set map[string]bool) string {
	return strings.Join(slices.Sorted(maps.Keys(set)), "\n")
}

// use records that the directory being resolved looked key up.
func (cx *crossIndex) use(key string) {
	if cx.used != nil {
		cx.used[key] = true
	}
}

// saveUses writes what dir looked up since startUses.
func (cx *crossIndex) saveUses(ctx context.Context, st Store, dir string) error {
	return putChanged(ctx, st, usesKVNamespace, dir, joinSorted(cx.used))
}

func (cx *crossIndex) startUses() { cx.used = map[string]bool{} }

func putChanged(ctx context.Context, st Store, namespace, key, value string) error {
	old, _, err := st.KVGet(ctx, namespace, key)
	if err != nil || old == value {
		return err
	}
	return st.KVSet(ctx, namespace, key, value)
}
