package index

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/FreePeak/LeanKG/internal/gitobj"
	"github.com/FreePeak/LeanKG/internal/jsts"
	"github.com/FreePeak/LeanKG/internal/store"
)

// A script edge can depend on any module of the project and on the files that
// configure where an import leads. So that an incremental run links as a first
// index does, every script file is linked again when one is added or removed,
// when what one shows to others changes, when a configuration the resolver read
// changes, and after a run that did not finish. A change inside a function body
// changes none of these.

const (
	tsSurfaceKVNamespace = "ts-surface" // script file -> hash of its surface
	tsConfigKVKey        = "ts_configs" // "path\thash" of each configuration read
	tsAliasKVKey         = "ts_aliases" // "file\talias\tqualified name": exported under another name
	tsEntryKVKey         = "ts_entries" // "file\tentryRecord": its entry points
)

// surface is a hash of what other files can take from m: its exports, its
// classes and base classes, and the members of its definitions.
func (m *tsModule) surface() string {
	var b strings.Builder
	bind := func(name string, x jsts.Binding) {
		sym := ""
		switch {
		case x.Kind == jsts.Defined && x.Def < len(m.qns):
			x.Name, x.Def = m.qns[x.Def], 0
		case x.Kind == jsts.Declared:
			sym, x.Def = m.sym(x.Def+1), 0
		case x.Kind == jsts.Local || x.Kind == jsts.Loose:
			sym, x.Def = m.valueSym(x), 0 // of File.Values, only the symbol makes an edge
		}
		fmt.Fprintf(&b, "%q %v %q\n", name, x, sym)
	}
	fmt.Fprintln(&b, m.file.Incomplete, m.file.Stars)
	for _, name := range slices.Sorted(maps.Keys(m.file.Exports)) {
		bind(name, m.file.Exports[name])
	}
	for _, class := range slices.Sorted(maps.Keys(m.file.Extends)) {
		bind(class, m.file.Extends[class])
	}
	for _, name := range slices.Sorted(maps.Keys(m.file.Types)) {
		bind("type "+name, m.file.Types[name])
	}
	for i, d := range m.file.Defs {
		if (d.Owner != "" || d.Kind == "class" || d.Tag) && i < len(m.qns) {
			fmt.Fprintln(&b, m.qns[i], d.Owner, d.Name, d.Kind, d.Returned, d.Tag, d.Replaced, d.Static)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(m.file.Instances)) {
		bind("instance "+name, m.file.Instances[name])
	}
	m.shapes(&b)
	// What another file takes an application from, or registers by calling.
	for _, name := range slices.Sorted(maps.Keys(m.file.Made)) {
		fmt.Fprint(&b, name)
		shape(&b, m.file.Made[name])
		fmt.Fprintln(&b)
	}
	for _, def := range slices.Sorted(maps.Keys(m.wraps)) {
		fmt.Fprintln(&b, "registers", m.definition(def), m.wraps[def])
	}
	return sha256Hex([]byte(b.String()))
}

// shape writes what a file that takes the value of c reads from it (see
// origin): what it starts at, its steps and the arguments that carry a prefix,
// never a line.
func shape(b *strings.Builder, c *jsts.Chain) {
	if c == nil {
		return
	}
	fmt.Fprintf(b, " %q %v %d %q %q", c.Name, c.New, c.Root.Kind, c.Root.Spec, c.Root.Name)
	if c.Type != nil {
		fmt.Fprintf(b, " %q %q", c.Type.Spec, c.Type.Name)
	}
	for _, s := range c.Segs {
		fmt.Fprintf(b, " %q %v", s.Name, s.Call)
		if carriesPrefix(s.Name) && len(s.Args) > 0 {
			a := s.Args[0]
			fmt.Fprintf(b, " %d %q %q %q", a.Kind, a.Text, a.Bind.Spec, a.Bind.Name)
		}
	}
	shape(b, c.Made)
}

// probe reads a configuration file and records what it held, also when it was
// not there.
func (p *tsProject) probe(rel string) ([]byte, bool) {
	src, ok := p.read(rel)
	hash := "-"
	if ok {
		hash = sha256Hex(src)
	}
	p.probed[rel] = hash
	return src, ok
}

// scriptsStale reports whether the edges of script files that did not change
// may differ from those of a first index.
func scriptsStale(ctx context.Context, st Store, p *tsProject, changed []string) (bool, error) {
	for _, rel := range changed {
		now := ""
		if m := p.module(rel); m != nil {
			p.wrappers(m)
			now = m.surface()
		}
		old, ok, err := st.KVGet(ctx, tsSurfaceKVNamespace, rel)
		if err != nil || !ok || old != now {
			return true, err
		}
	}
	old, _, err := st.KVGet(ctx, rootKVNamespace, tsConfigKVKey)
	if err != nil {
		return false, err
	}
	for _, line := range splitLines(old) {
		rel, hash, _ := strings.Cut(line, "\t")
		if p.probe(rel); p.probed[rel] != hash {
			return true, nil
		}
	}
	return false, nil
}

// relinkScripts replaces the call edges of the script files of cands that the
// run has not linked. It stops between files once spent is closed.
func relinkScripts(ctx context.Context, st Store, p *tsProject, cands []candidate, linked map[string]bool, rd *gitobj.Reader, spent <-chan struct{}) error {
	wctx := context.WithoutCancel(ctx)
	for _, c := range cands {
		if !isScriptLang(c.lang) || linked[c.rel] || SpecialistClaim(c.rel) {
			continue
		}
		select {
		case <-spent:
			if err := ctx.Err(); err != nil {
				return err
			}
			return ErrBudget
		default:
		}
		fes, err := extractSiblings(ctx, []candidate{c}, nil, rd, p)
		if err != nil {
			return err
		}
		for _, fe := range fes {
			if err := st.ReplaceFileRelationships(wctx, fe.rel, edgeTypesOf(fe), callEdges(fe, fe.rels)); err != nil {
				return err
			}
		}
	}
	return nil
}

// aliases is the definitions that m exports under a name that is not theirs.
func (p *tsProject) aliases(m *tsModule) []string {
	var out []string
	add := func(name string, v tsValue) {
		if v.isDef() && v.mod.file.Defs[v.def].Name != name {
			out = append(out, name+"\t"+v.qn())
		}
		if _, own, _ := strings.Cut(v.sym, "::"); v.sym != "" && own != name && !strings.HasPrefix(own, name+" (") {
			out = append(out, name+"\t"+v.sym)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(m.file.Exports)) {
		if name != "=" {
			add(name, p.value(m, m.file.Exports[name], 0))
		}
	}
	for _, name := range slices.Sorted(maps.Keys(m.file.Types)) {
		add(name, p.typed(m, m.file.Types[name], 0))
	}
	return out
}

// ScriptAliases is the other names under which the indexed script files export
// the definitions qns.
func ScriptAliases(ctx context.Context, kv store.KV, qns map[string]bool) ([]string, error) {
	recorded, _, err := kv.KVGet(ctx, rootKVNamespace, tsAliasKVKey)
	out := map[string]bool{}
	for _, line := range splitLines(recorded) {
		if f := strings.SplitN(line, "\t", 3); len(f) == 3 && qns[f[2]] {
			out[f[1]] = true
		}
	}
	return slices.Sorted(maps.Keys(out)), err
}

// saveScriptState records, at the end of a run, what the next one compares
// against and what a query looks up.
func saveScriptState(ctx context.Context, st Store, p *tsProject, gone []string, all bool) error {
	// A run that did not load the tags' places links every file: it records them
	// all, also when no use asked, so that a later run finds them.
	if p.services == nil {
		p.collectServices()
	}
	if p.places != nil {
		if err := putRecords(ctx, st, tsServiceKVKey, p.places, true); err != nil {
			return err
		}
	}
	aliases := map[string][]string{}
	for _, rel := range slices.Sorted(maps.Keys(p.mods)) {
		if m := p.mods[rel]; m != nil {
			p.wrappers(m)
			if err := putChanged(ctx, st, tsSurfaceKVNamespace, rel, m.surface()); err != nil {
				return err
			}
			aliases[rel] = p.aliases(m)
		}
	}
	for _, rel := range gone {
		if IsScriptPath(rel) {
			if err := putChanged(ctx, st, tsSurfaceKVNamespace, rel, ""); err != nil {
				return err
			}
			aliases[rel] = nil
		}
	}
	// One row for all files: a row each would be a write of its own.
	entries := map[string][]string{}
	for rel, record := range p.records {
		entries[rel] = nil
		if record != "" {
			entries[rel] = []string{record}
		}
	}
	for _, rel := range gone {
		entries[rel] = nil
	}
	if err := putRecords(ctx, st, tsEntryKVKey, entries, all); err != nil {
		return err
	}
	if err := putRecords(ctx, st, tsAliasKVKey, aliases, all); err != nil {
		return err
	}
	configs := map[string][]string{}
	for rel, hash := range p.probed {
		configs[rel] = []string{hash}
	}
	return putRecords(ctx, st, tsConfigKVKey, configs, all)
}

// putRecords rewrites the "file\t..." lines under key: the lines of each file of
// now are replaced by its own. After a run that linked every script file, all,
// only the files of now remain.
func putRecords(ctx context.Context, st Store, key string, now map[string][]string, all bool) error {
	lines := map[string]bool{}
	if !all {
		old, _, err := st.KVGet(ctx, rootKVNamespace, key)
		if err != nil {
			return err
		}
		for _, line := range splitLines(old) {
			rel, _, _ := strings.Cut(line, "\t")
			if _, replaced := now[rel]; !replaced {
				lines[line] = true
			}
		}
	}
	for rel, rest := range now {
		for _, r := range rest {
			lines[rel+"\t"+r] = true
		}
	}
	return putChanged(ctx, st, rootKVNamespace, key, joinSorted(lines))
}
