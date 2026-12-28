package core

import (
	"context"

	"github.com/FreePeak/LeanKG/internal/graph"
	"github.com/FreePeak/LeanKG/internal/store"
)

// Element and Relationship are the store's row types. Transports that serve
// the graph (internal/web) name them through core, so they do not import
// internal/store.
type (
	Element      = store.Element
	Relationship = store.Relationship
)

// graphRelationshipLimit caps the full relationship read. The store caps
// RelationshipsAll at 1000 rows when limit<=0; the graph endpoints need every
// edge. ponytail: a streaming iterator is the upgrade path.
const graphRelationshipLimit = 1 << 20

// GraphElements reads every element row, in the store's order.
func (e *Engine) GraphElements(ctx context.Context) ([]Element, error) {
	return e.st.Elements(ctx)
}

// ElementsContaining is the elements whose name or file path contains text,
// the shortest names first, without content (store.ElementReader).
func (e *Engine) ElementsContaining(ctx context.Context, text, elementType, filePath string, limit int) ([]Element, error) {
	return e.st.ElementsContaining(ctx, text, elementType, filePath, limit)
}

// ElementLookup finds elements by qualified name as the callers walk does: each
// file is read once for the life of the lookup, without content where the store
// can.
func (e *Engine) ElementLookup() func(ctx context.Context, qualifiedName string) (Element, bool, error) {
	reads := e.graphReads()
	return func(ctx context.Context, qualifiedName string) (Element, bool, error) {
		els, err := reads.FindExact(ctx, qualifiedName)
		if err != nil {
			return Element{}, false, err
		}
		el, ok := graph.ExactQN(els, qualifiedName)
		return el, ok, nil
	}
}

// ElementsInFile is the elements of one file, without content where the store
// can.
func (e *Engine) ElementsInFile(ctx context.Context, path string) ([]Element, error) {
	if heads, ok := e.st.(headReader); ok {
		return heads.ElementHeadsInFile(ctx, path)
	}
	return e.st.ElementsInFile(ctx, path)
}

// GraphRelationships reads the whole relationship table.
func (e *Engine) GraphRelationships(ctx context.Context) ([]Relationship, error) {
	return e.st.RelationshipsAll(ctx, graphRelationshipLimit)
}

// ElementCount counts the element rows.
func (e *Engine) ElementCount(ctx context.Context) (int, error) {
	return e.st.ElementCount(ctx)
}
