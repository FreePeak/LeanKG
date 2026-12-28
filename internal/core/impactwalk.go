package core

import (
	"context"
	"slices"

	"github.com/FreePeak/LeanKG/internal/graph"
	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/store"
)

// What an impact walk may follow. A type's mentions lead to everyone who names
// it, so a walk that climbs from a method to its class would list every user of
// the class as a type. An edge that only a type states (index.InTypeKey) is
// followed into a symbol that the seeds are reached from by mentions,
// inheritance and typeof alone, with no function or method on the way. Nothing
// else is filtered, so the walk is the plain one wherever no type speaks.

// walkReads is what a walk reads of the store.
type walkReads interface {
	FindExact(ctx context.Context, name string) ([]store.Element, error)
	FindCapped(ctx context.Context, name string) (store.Matches, error)
	Elements(ctx context.Context) ([]store.Element, error)
	Outgoing(ctx context.Context, source string) ([]store.Relationship, error)
	Incoming(ctx context.Context, target string) ([]store.Relationship, error)
}

type typedWalk struct {
	walkReads
	seeds []string
	depth int
	// open is the symbols whose mentions are followed, read when a type first
	// speaks.
	open map[string]bool
}

// impactReads is reads for one impact walk of depth steps from seeds.
func impactReads(reads walkReads, seeds []string, depth int) walkReads {
	if depth <= 0 {
		depth = graph.DefaultDepth
	}
	return &typedWalk{walkReads: reads, seeds: seeds, depth: min(depth, graph.MaxDepth)}
}

// kind is the element type of qn, "" for none.
func (w *typedWalk) kind(ctx context.Context, qn string) (string, error) {
	els, err := w.FindExact(ctx, qn)
	for _, el := range els {
		if el.QualifiedName == qn {
			return el.ElementType, err
		}
	}
	return "", err
}

// opened is what the walk can reach from the seeds by references, implements
// and inherits_from through symbols that are no function or method. It is read
// apart from the walk, which may meet a symbol by another way first.
func (w *typedWalk) opened(ctx context.Context) (map[string]bool, error) {
	if w.open != nil {
		return w.open, nil
	}
	open := map[string]bool{}
	var next []string
	admit := func(qn string) error {
		if open[qn] || len(open) >= graph.NodeBudget {
			return nil
		}
		kind, err := w.kind(ctx, qn)
		if kind != "function" && kind != "method" {
			open[qn], next = true, append(next, qn)
		}
		return err
	}
	for _, qn := range w.seeds {
		if err := admit(qn); err != nil {
			return nil, err
		}
	}
	for d := 1; d < w.depth && len(next) > 0; d++ {
		frontier := next
		next = nil
		for _, qn := range frontier {
			rels, err := w.walkReads.Incoming(ctx, qn)
			if err != nil {
				return nil, err
			}
			for _, r := range rels {
				if r.RelType != "references" && r.RelType != "implements" && r.RelType != "inherits_from" {
					continue
				}
				if err := admit(r.Source); err != nil {
					return nil, err
				}
			}
		}
	}
	w.open = open
	return open, nil
}

func (w *typedWalk) Incoming(ctx context.Context, target string) ([]store.Relationship, error) {
	rels, err := w.walkReads.Incoming(ctx, target)
	if err != nil || !index.IsScriptPath(fileOfQN(target)) {
		return rels, err
	}
	// A constant that a call or "new" of target builds has a type the index
	// does not know: who names "typeof" it stays in the walk.
	for _, r := range rels {
		if r.RelType != "calls" {
			continue
		}
		kind, err := w.kind(ctx, r.Source)
		if err != nil {
			return nil, err
		}
		if kind != "constant" {
			continue
		}
		open, err := w.opened(ctx)
		if err != nil {
			return nil, err
		}
		open[r.Source] = true
	}
	inType := func(r store.Relationship) bool { said, _ := r.Metadata[index.InTypeKey].(bool); return said }
	if !slices.ContainsFunc(rels, inType) {
		return rels, nil
	}
	open, err := w.opened(ctx)
	if err != nil {
		return nil, err
	}
	if !open[target] {
		return slices.DeleteFunc(slices.Clone(rels), inType), nil
	}
	// What names an open target is open too, also one found on the way.
	for _, r := range rels {
		if !inType(r) {
			continue
		}
		kind, err := w.kind(ctx, r.Source)
		if err != nil {
			return nil, err
		}
		if kind != "function" && kind != "method" {
			open[r.Source] = true
		}
	}
	return rels, nil
}
