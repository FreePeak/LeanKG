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
	usesKVNamespace    = "go-uses"    // directory -> the keys below it looked up
	relinkKVKey        = "go_relink_dirs"
)

// A key names one lookup across directories.
func qualKey(dir, name string) string { return "q\t" + dir + "\t" + name } // pkg.name
func typeKey(dir, name string) string { return "t\t" + dir + "\t" + name } // methods of a type or interface
func funcKey(dir, name string) string { return "f\t" + dir + "\t" + name } // result types of a function
func dispatchKey(name string) string  { return "m\t" + name }              // every method of a name
func importKey(base string) string    { return "b\t" + base }              // which directory an import is

// changedKeys adds to keys every lookup in dir that can answer differently
// between the old and new surface and declaration lines.
func changedKeys(keys map[string]bool, dir string, oldSurface, newSurface, oldDecls, newDecls string) {
	if (oldSurface == "") != (newSurface == "") && dir != "." {
		keys[importKey(baseOf(dir))] = true
	}
	types := map[string]bool{} // types whose method set may differ
	for _, line := range differingLines(oldSurface, newSurface) {
		f := strings.Split(line, "\t")
		if len(f) != 3 {
			continue
		}
		name, qn, etype := f[0], f[1], f[2]
		if etype == "method" {
			types[ownerOf(qn)] = true
			keys[dispatchKey(name)] = true
			continue
		}
		keys[qualKey(dir, name)] = true
		keys[typeKey(dir, name)] = true
	}
	for _, line := range differingLines(oldDecls, newDecls) {
		f := strings.Split(line, "\t")
		switch {
		case len(f) == 5 && f[1] == "r":
			keys[funcKey(dir, f[0])] = true
		case len(f) > 1:
			types[f[0]] = true
		}
	}
	// A type that gained or lost a method may now satisfy, or stop satisfying,
	// an interface called through any of its methods.
	before, after := parseDeclLines(oldDecls), parseDeclLines(newDecls)
	for t := range types {
		keys[typeKey(dir, t)] = true
		for _, m := range slices.Concat(before.methods[t], after.methods[t], before.ifaces[t].methods, after.ifaces[t].methods) {
			keys[dispatchKey(m)] = true
		}
	}
}

// differingLines are the lines in exactly one of a and b.
func differingLines(a, b string) []string {
	if a == b {
		return nil
	}
	count := map[string]int{}
	for _, l := range splitLines(a) {
		count[l]++
	}
	for _, l := range splitLines(b) {
		count[l]--
	}
	var out []string
	for l, n := range count {
		if n != 0 {
			out = append(out, l)
		}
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

// saveUses writes what dir looked up since startUses. It goes before the
// records of the directory's files, so a stopped run looks the directory up
// again.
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
