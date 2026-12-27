package index

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/FreePeak/LeanKG/internal/gitobj"
	"github.com/FreePeak/LeanKG/internal/jsts"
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
)

// surface is a hash of what other files can take from m: its exports, its
// classes and base classes, and the members of its definitions.
func (m *tsModule) surface() string {
	var b strings.Builder
	bind := func(name string, x jsts.Binding) {
		if x.Kind == jsts.Defined && x.Def < len(m.qns) {
			x.Name, x.Def = m.qns[x.Def], 0
		}
		fmt.Fprintf(&b, "%q %v\n", name, x)
	}
	fmt.Fprintln(&b, m.file.Incomplete, m.file.Stars)
	for _, name := range slices.Sorted(maps.Keys(m.file.Exports)) {
		bind(name, m.file.Exports[name])
	}
	for _, class := range slices.Sorted(maps.Keys(m.file.Extends)) {
		bind(class, m.file.Extends[class])
	}
	for i, d := range m.file.Defs {
		if (d.Owner != "" || d.Kind == "class") && i < len(m.qns) {
			fmt.Fprintln(&b, m.qns[i], d.Owner, d.Name, d.Kind)
		}
	}
	return sha256Hex([]byte(b.String()))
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
		fes, err := extractSiblings(ctx, []candidate{c}, nil, rd)
		if err != nil {
			return err
		}
		for _, fe := range fes {
			if err := st.ReplaceFileRelationships(wctx, fe.rel, callEdgeTypes, callEdges(p.relationships(fe))); err != nil {
				return err
			}
		}
	}
	return nil
}

// saveScriptState records, at the end of a run, what the next one compares
// against. After a run that linked every script file the configurations read
// are those of this run alone.
func saveScriptState(ctx context.Context, st Store, p *tsProject, gone []string, all bool) error {
	for _, rel := range slices.Sorted(maps.Keys(p.mods)) {
		if m := p.mods[rel]; m != nil {
			if err := putChanged(ctx, st, tsSurfaceKVNamespace, rel, m.surface()); err != nil {
				return err
			}
		}
	}
	for _, rel := range gone {
		if IsScriptPath(rel) {
			if err := putChanged(ctx, st, tsSurfaceKVNamespace, rel, ""); err != nil {
				return err
			}
		}
	}
	configs := map[string]string{}
	if !all {
		old, _, err := st.KVGet(ctx, rootKVNamespace, tsConfigKVKey)
		if err != nil {
			return err
		}
		for _, line := range splitLines(old) {
			rel, hash, _ := strings.Cut(line, "\t")
			configs[rel] = hash
		}
	}
	maps.Copy(configs, p.probed)
	lines := map[string]bool{}
	for rel, hash := range configs {
		lines[rel+"\t"+hash] = true
	}
	return putChanged(ctx, st, rootKVNamespace, tsConfigKVKey, joinSorted(lines))
}
