package core

import (
	"context"
	"slices"

	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/store"
)

// What an impact walk may follow. A type's mentions lead to everyone who names
// it, so a walk that climbs from a method to its class would list every user of
// the class as a type. An edge that only a type states (index.InTypeKey) is
// followed into a seed that is no function or method, and into a type, class or
// enum that such a type, class or enum seed reached in one step. Nothing else
// is filtered, so the walk is the plain one wherever no type speaks.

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
	seeds map[string]bool
	// near is what a type, class or enum seed reached in one step: the seeds
	// are read before anything else.
	near map[string]bool
}

// impactReads is reads for one impact walk from seeds.
func impactReads(reads walkReads, seeds []string) walkReads {
	w := &typedWalk{walkReads: reads, seeds: map[string]bool{}, near: map[string]bool{}}
	for _, qn := range seeds {
		w.seeds[qn] = true
	}
	return w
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

func isTypeKind(kind string) bool { return kind == "type" || kind == "class" || kind == "enum" }

func (w *typedWalk) Incoming(ctx context.Context, target string) ([]store.Relationship, error) {
	rels, err := w.walkReads.Incoming(ctx, target)
	if err != nil || !index.IsScriptPath(fileOfQN(target)) {
		return rels, err
	}
	inType := func(r store.Relationship) bool { said, _ := r.Metadata[index.InTypeKey].(bool); return said }
	seed := w.seeds[target]
	if !seed && !slices.ContainsFunc(rels, inType) {
		return rels, nil
	}
	kind, err := w.kind(ctx, target)
	if err != nil {
		return nil, err
	}
	follow := seed && kind != "function" && kind != "method" || w.near[target] && isTypeKind(kind)
	if !follow {
		rels = slices.DeleteFunc(slices.Clone(rels), inType)
	}
	if seed && isTypeKind(kind) {
		for _, r := range rels {
			if r.RelType != "contains" {
				w.near[r.Source] = true
			}
		}
	}
	return rels, nil
}
